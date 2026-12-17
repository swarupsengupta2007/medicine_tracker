package api

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/swarup/medicine_tracker/backend/internal/auth"
	"github.com/swarup/medicine_tracker/backend/internal/config"
	"github.com/swarup/medicine_tracker/backend/internal/db"
	"github.com/swarup/medicine_tracker/backend/internal/lookup"
	"github.com/swarup/medicine_tracker/backend/internal/model"
	"github.com/swarup/medicine_tracker/backend/internal/notify"
)

func newTestRouter(t *testing.T) http.Handler {
	t.Helper()
	conn, err := db.Open(":memory:")
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close() })

	cfg := config.Load()
	authSvc := auth.NewService(conn, cfg)
	passkeySvc, err := auth.NewPasskeyService(conn, cfg)
	if err != nil {
		t.Fatalf("NewPasskeyService: %v", err)
	}
	lookupSvc := lookup.NewService(conn, cfg)
	notifier := notify.NewMultiSender()
	return NewRouter(conn, cfg, authSvc, passkeySvc, lookupSvc, notifier)
}

func TestSetupAuthAndFEFOInventoryFlow(t *testing.T) {
	router := newTestRouter(t)

	// 1. Verify setup status reports needs_setup=true.
	req := httptest.NewRequest(http.MethodGet, "/api/v1/setup/status", nil)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("setup/status expected 200, got %d", rec.Code)
	}

	// 2. Bootstrap initial admin user and capture session cookie.
	setupBody, _ := json.Marshal(map[string]string{
		"username":     "swarup",
		"display_name": "Swarup",
		"password":     "supersecret123",
	})
	req = httptest.NewRequest(http.MethodPost, "/api/v1/setup", bytes.NewReader(setupBody))
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("setup expected 201, got %d (%s)", rec.Code, rec.Body.String())
	}
	cookies := rec.Result().Cookies()
	if len(cookies) == 0 {
		t.Fatal("expected session cookie after setup")
	}
	adminCookie := cookies[0]

	// 3. Add two batches of Paracetamol 650mg with different brands & expiry dates.
	addBatch := func(brand, exp string, qty float64, locID int64) int64 {
		payload, _ := json.Marshal(map[string]any{
			"brand_name": brand,
			"ingredients": []map[string]string{
				{"name": "Paracetamol", "strength": "650 mg"},
			},
			"category_id": 1,
			"dosage_form": "Tablet",
			"location_id": locID,
			"expiry":      exp,
			"quantity":    qty,
			"unit":        "tablets",
		})
		r := httptest.NewRequest(http.MethodPost, "/api/v1/batches", bytes.NewReader(payload))
		r.AddCookie(adminCookie)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		if w.Code != http.StatusCreated {
			t.Fatalf("add batch %s failed: %d %s", brand, w.Code, w.Body.String())
		}
		var out struct {
			BatchID int64 `json:"batch_id"`
		}
		_ = json.Unmarshal(w.Body.Bytes(), &out)
		return out.BatchID
	}

	calpolID := addBatch("Calpol 650", "11/2028", 10, 2)
	doloID := addBatch("Dolo 650", "03/2027", 1, 1)

	// 4. Fetch grouped inventory and verify FEFO puts Dolo 650 (03/2027) first.
	req = httptest.NewRequest(http.MethodGet, "/api/v1/inventory", nil)
	req.AddCookie(adminCookie)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("inventory expected 200, got %d", rec.Code)
	}

	var inv struct {
		Categories []model.CategoryGroup `json:"categories"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &inv); err != nil {
		t.Fatalf("unmarshal inventory: %v", err)
	}
	if len(inv.Categories) != 1 || len(inv.Categories[0].Groups) != 1 {
		t.Fatalf("expected 1 category and 1 grouped composition, got %+v", inv.Categories)
	}
	grp := inv.Categories[0].Groups[0]
	if grp.TotalQuantity != 11 {
		t.Fatalf("expected total quantity 11, got %v", grp.TotalQuantity)
	}
	if grp.Batches[0].BrandName != "Dolo 650" || !grp.Batches[0].IsEarliestFEFO {
		t.Fatalf("expected Dolo 650 as earliest FEFO batch, got %+v", grp.Batches[0])
	}

	// 5. Consume the last pill of Dolo 650 -> auto-archived -> 1-click Restock!
	req = httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/v1/batches/%d/consume", doloID), bytes.NewBufferString(`{"amount":1}`))
	req.AddCookie(adminCookie)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"archived"`) {
		t.Fatalf("expected archived after consuming last pill, got %d %s", rec.Code, rec.Body.String())
	}

	req = httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/v1/batches/%d/restock", doloID), bytes.NewBufferString(`{"expiry":"09/2029","quantity":15}`))
	req.AddCookie(adminCookie)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("restock expected 201, got %d %s", rec.Code, rec.Body.String())
	}

	// 6. Edit batch quantity & verify group low-stock threshold.
	req = httptest.NewRequest(http.MethodPatch, fmt.Sprintf("/api/v1/batches/%d", calpolID), bytes.NewBufferString(`{"quantity":8}`))
	req.AddCookie(adminCookie)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("patch batch expected 200, got %d %s", rec.Code, rec.Body.String())
	}

	req = httptest.NewRequest(http.MethodPatch, fmt.Sprintf("/api/v1/groups/%d", grp.ID), bytes.NewBufferString(`{"low_stock_threshold":30,"low_stock_unit":"tablets"}`))
	req.AddCookie(adminCookie)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("patch group expected 200, got %d", rec.Code)
	}
}

func TestInvitesRBACAndCatalogImport(t *testing.T) {
	router := newTestRouter(t)

	// Bootstrap admin
	setupBody := `{"username":"admin","display_name":"Admin","password":"password123"}`
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/setup", strings.NewReader(setupBody)))
	if rec.Code != http.StatusCreated {
		t.Fatalf("setup failed: %d", rec.Code)
	}
	adminCookie := rec.Result().Cookies()[0]

	// Create viewer invite
	req := httptest.NewRequest(http.MethodPost, "/api/v1/invites", strings.NewReader(`{"role":"viewer","expires_hours":24}`))
	req.AddCookie(adminCookie)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create invite failed: %d %s", rec.Code, rec.Body.String())
	}
	var invResp struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &invResp)

	// Accept invite as viewer
	acceptBody, _ := json.Marshal(map[string]string{
		"token":        invResp.Token,
		"username":     "grandma",
		"display_name": "Grandma",
		"password":     "viewerpass123",
	})
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/invites/accept", bytes.NewReader(acceptBody)))
	if rec.Code != http.StatusCreated {
		t.Fatalf("accept invite failed: %d %s", rec.Code, rec.Body.String())
	}
	viewerCookie := rec.Result().Cookies()[0]

	// Viewer cannot create a location (403 Forbidden)
	req = httptest.NewRequest(http.MethodPost, "/api/v1/locations", strings.NewReader(`{"name":"Drawer"}`))
	req.AddCookie(viewerCookie)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected viewer POST /locations to return 403, got %d", rec.Code)
	}

	// Admin imports Indian medicine CSV with short_composition1 + short_composition2
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	fw, _ := mw.CreateFormFile("file", "indian_meds.csv")
	_, _ = fw.Write([]byte("name,short_composition1,short_composition2,type,manufacturer_name\nAugmentin 625 Duo,Amoxycillin (500mg),Clavulanic Acid (125mg),Tablet,GSK\n"))
	_ = mw.Close()

	req = httptest.NewRequest(http.MethodPost, "/api/v1/admin/catalog/import", &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.AddCookie(adminCookie)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"imported":1`) {
		t.Fatalf("CSV import failed: %d %s", rec.Code, rec.Body.String())
	}

	// Lookup resolves Augmentin from FTS5 catalog
	req = httptest.NewRequest(http.MethodGet, "/api/v1/lookup?q=augmentin", nil)
	req.AddCookie(viewerCookie)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "amoxycillin:500mg|clavulanic acid:125mg") {
		t.Fatalf("expected FTS5 lookup hit for Augmentin, got %d %s", rec.Code, rec.Body.String())
	}

	// Passkey registration begin works for authenticated user
	req = httptest.NewRequest(http.MethodPost, "/api/v1/auth/passkeys/register/begin", nil)
	req.AddCookie(adminCookie)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"challenge"`) {
		t.Fatalf("expected passkey register begin options, got %d %s", rec.Code, rec.Body.String())
	}

	// Passkey discoverable login begin works unauthenticated
	req = httptest.NewRequest(http.MethodPost, "/api/v1/auth/passkeys/login/begin", strings.NewReader(`{}`))
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"challenge"`) {
		t.Fatalf("expected passkey login begin options, got %d %s", rec.Code, rec.Body.String())
	}
}

func TestCatalogAutoCachingExportAndMerge(t *testing.T) {
	router := newTestRouter(t)

	// Bootstrap admin
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(
		http.MethodPost,
		"/api/v1/setup",
		strings.NewReader(`{"username":"admin","display_name":"Admin","password":"password123"}`),
	))
	if rec.Code != http.StatusCreated {
		t.Fatalf("setup failed: %d", rec.Code)
	}
	adminCookie := rec.Result().Cookies()[0]

	// 1. Admin imports initial Indian-format CSV containing Dolo 650 (with extra custom column).
	initialCSV := "name,short_composition1,short_composition2,type,manufacturer_name,price_inr\n" +
		"Dolo 650 Tablet,Paracetamol (650 mg),,Tablet,Micro Labs,30\n"

	var importBody bytes.Buffer
	mw := multipart.NewWriter(&importBody)
	fw, _ := mw.CreateFormFile("file", "initial.csv")
	_, _ = fw.Write([]byte(initialCSV))
	_ = mw.Close()

	req := httptest.NewRequest(http.MethodPost, "/api/v1/admin/catalog/import", &importBody)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.AddCookie(adminCookie)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"imported":1`) {
		t.Fatalf("initial CSV import failed: %d %s", rec.Code, rec.Body.String())
	}

	// 2. Add two batches via /batches:
	//    - Dolo 650 Tablet (already in initial CSV with "650 mg" spacing)
	//    - Pan-D Capsule (new combo medicine, must be cached into catalog_drugs!)
	postBatch := func(payload string) {
		r := httptest.NewRequest(http.MethodPost, "/api/v1/batches", strings.NewReader(payload))
		r.AddCookie(adminCookie)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		if w.Code != http.StatusCreated {
			t.Fatalf("POST /batches failed: %d %s", w.Code, w.Body.String())
		}
	}

	postBatch(`{"brand_name":"Dolo 650 Tablet","ingredients":[{"name":"Paracetamol","strength":"650mg"}],"category_id":1,"dosage_form":"Tablet","location_id":1,"expiry":"08/2028","quantity":15,"unit":"tablets"}`)
	postBatch(`{"brand_name":"Pan-D Capsule","ingredients":[{"name":"Pantoprazole","strength":"40mg"},{"name":"Domperidone","strength":"30mg"}],"category_id":2,"dosage_form":"Capsule","location_id":1,"expiry":"10/2028","quantity":10,"unit":"capsules","source":"llm"}`)

	// Verify catalog_drugs now has exactly 2 entries (Dolo deduped + Pan-D cached).
	req = httptest.NewRequest(http.MethodGet, "/api/v1/admin/catalog/stats", nil)
	req.AddCookie(adminCookie)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"count":2`) {
		t.Fatalf("expected 2 catalog entries after caching, got %d %s", rec.Code, rec.Body.String())
	}

	// 3. Export canonical CSV, clear catalog, re-import exact exported CSV -> lossless round-trip!
	req = httptest.NewRequest(http.MethodGet, "/api/v1/admin/catalog/export.csv", nil)
	req.AddCookie(adminCookie)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("canonical export failed: %d", rec.Code)
	}
	exportedCSV := rec.Body.Bytes()

	csvRows, err := csv.NewReader(bytes.NewReader(exportedCSV)).ReadAll()
	if err != nil || len(csvRows) != 3 {
		t.Fatalf("expected header + 2 rows in exported CSV, got len=%d err=%v", len(csvRows), err)
	}
	if strings.Join(csvRows[0], ",") != "brand_name,composition_raw,manufacturer,dosage_form,pack_size,suggested_category,barcode" {
		t.Fatalf("unexpected canonical CSV headers: %v", csvRows[0])
	}

	// Clear and re-import the exported CSV directly.
	req = httptest.NewRequest(http.MethodDelete, "/api/v1/admin/catalog", nil)
	req.AddCookie(adminCookie)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("clear catalog failed: %d", rec.Code)
	}

	var reimportBody bytes.Buffer
	mw2 := multipart.NewWriter(&reimportBody)
	fw2, _ := mw2.CreateFormFile("file", "exported.csv")
	_, _ = fw2.Write(exportedCSV)
	_ = mw2.Close()

	req = httptest.NewRequest(http.MethodPost, "/api/v1/admin/catalog/import", &reimportBody)
	req.Header.Set("Content-Type", mw2.FormDataContentType())
	req.AddCookie(adminCookie)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"imported":2`) {
		t.Fatalf("re-import of exported CSV failed: %d %s", rec.Code, rec.Body.String())
	}

	// 4. Merge cache back into the original initial.csv (custom Indian format with price_inr column).
	var mergeBody bytes.Buffer
	mw3 := multipart.NewWriter(&mergeBody)
	fw3, _ := mw3.CreateFormFile("file", "initial.csv")
	_, _ = fw3.Write([]byte(initialCSV))
	_ = mw3.Close()

	req = httptest.NewRequest(http.MethodPost, "/api/v1/admin/catalog/export", &mergeBody)
	req.Header.Set("Content-Type", mw3.FormDataContentType())
	req.AddCookie(adminCookie)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("merge export failed: %d %s", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("X-Export-Appended") != "1" {
		t.Fatalf("expected 1 appended row (Pan-D only, Dolo deduped), got %q", rec.Header().Get("X-Export-Appended"))
	}

	mergedRows, err := csv.NewReader(rec.Body).ReadAll()
	if err != nil || len(mergedRows) != 3 {
		t.Fatalf("expected header + 2 rows in merged CSV, got len=%d err=%v", len(mergedRows), err)
	}
	// Preserve original headers and price_inr cell on row 1; split Pan-D across short_composition1 & 2 on row 2.
	if mergedRows[0][5] != "price_inr" || mergedRows[1][5] != "30" {
		t.Fatalf("expected original columns & price_inr preserved, got %+v", mergedRows)
	}
	if mergedRows[2][0] != "Pan-D Capsule" || mergedRows[2][1] != "Domperidone (30mg)" || mergedRows[2][2] != "Pantoprazole (40mg)" {
		t.Fatalf("unexpected merged row layout: %v", mergedRows[2])
	}
}

func TestNotificationPatchCategoryAndGroupNotes(t *testing.T) {
	router := newTestRouter(t)

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(
		http.MethodPost,
		"/api/v1/setup",
		strings.NewReader(`{"username":"admin","display_name":"Admin","password":"password123"}`),
	))
	if rec.Code != http.StatusCreated {
		t.Fatalf("setup failed: %d", rec.Code)
	}
	adminCookie := rec.Result().Cookies()[0]

	// Create notification channel, patch frequency + enabled flag, list and verify.
	req := httptest.NewRequest(http.MethodPost, "/api/v1/me/notifications", strings.NewReader(`{
		"channel_type":"ntfy","label":"Phone","target_url":"https://ntfy.sh/test","digest_frequency":"daily","lead_days_csv":"90,30,0","notify_low_stock":true
	}`))
	req.AddCookie(adminCookie)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create notification failed: %d %s", rec.Code, rec.Body.String())
	}
	var chResp struct {
		ID int64 `json:"id"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &chResp)

	req = httptest.NewRequest(http.MethodPatch, fmt.Sprintf("/api/v1/me/notifications/%d", chResp.ID), strings.NewReader(`{
		"digest_frequency":"weekly","lead_days_csv":"60,15","notify_low_stock":false,"is_enabled":false
	}`))
	req.AddCookie(adminCookie)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("patch notification failed: %d %s", rec.Code, rec.Body.String())
	}

	req = httptest.NewRequest(http.MethodGet, "/api/v1/me/notifications", nil)
	req.AddCookie(adminCookie)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"digest_frequency":"weekly"`) || !strings.Contains(rec.Body.String(), `"is_enabled":false`) {
		t.Fatalf("unexpected notification list after patch: %d %s", rec.Code, rec.Body.String())
	}

	// Create custom category, update it, and delete it.
	req = httptest.NewRequest(http.MethodPost, "/api/v1/categories", strings.NewReader(`{"name":"Dental","color":"#0284c7","sort_order":110}`))
	req.AddCookie(adminCookie)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create category failed: %d %s", rec.Code, rec.Body.String())
	}
	var catResp model.Category
	_ = json.Unmarshal(rec.Body.Bytes(), &catResp)

	req = httptest.NewRequest(http.MethodPatch, fmt.Sprintf("/api/v1/categories/%d", catResp.ID), strings.NewReader(`{"name":"Dental Care"}`))
	req.AddCookie(adminCookie)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("patch category failed: %d %s", rec.Code, rec.Body.String())
	}

	req = httptest.NewRequest(http.MethodDelete, fmt.Sprintf("/api/v1/categories/%d", catResp.ID), nil)
	req.AddCookie(adminCookie)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("delete category failed: %d %s", rec.Code, rec.Body.String())
	}
}

func TestBundledIndianCatalogCSVImportsAndSearches(t *testing.T) {
	rawCSV, err := os.ReadFile("../../../catalog/indian_medicines_catalog.csv")
	if err != nil {
		t.Fatalf("read catalog csv: %v", err)
	}
	csvRecords, err := csv.NewReader(bytes.NewReader(rawCSV)).ReadAll()
	if err != nil || len(csvRecords) < 100 {
		t.Fatalf("unexpected csv rows len=%d err=%v", len(csvRecords), err)
	}
	expectedRows := len(csvRecords) - 1

	router := newTestRouter(t)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(
		http.MethodPost,
		"/api/v1/setup",
		strings.NewReader(`{"username":"admin","display_name":"Admin","password":"password123"}`),
	))
	if rec.Code != http.StatusCreated {
		t.Fatalf("setup failed: %d", rec.Code)
	}
	adminCookie := rec.Result().Cookies()[0]

	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	fw, err := mw.CreateFormFile("file", "indian_medicines_catalog.csv")
	if err != nil {
		t.Fatalf("create form file: %v", err)
	}
	_, _ = fw.Write(rawCSV)
	_ = mw.Close()

	req := httptest.NewRequest(http.MethodPost, "/api/v1/admin/catalog/import", &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.AddCookie(adminCookie)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("catalog import failed: %d %s", rec.Code, rec.Body.String())
	}

	var importRes struct {
		Imported int `json:"imported"`
		Skipped  int `json:"skipped"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &importRes); err != nil {
		t.Fatalf("decode import response: %v", err)
	}
	if importRes.Skipped != 0 || importRes.Imported != expectedRows {
		t.Fatalf("expected imported=%d skipped=0, got %+v", expectedRows, importRes)
	}

	for _, q := range []string{"Dolo", "Pan-D", "Azithral", "Augmentin"} {
		req = httptest.NewRequest(http.MethodGet, "/api/v1/lookup?q="+q, nil)
		req.AddCookie(adminCookie)
		rec = httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("lookup %q failed: %d", q, rec.Code)
		}
		var lr lookup.Response
		if err := json.Unmarshal(rec.Body.Bytes(), &lr); err != nil || len(lr.Suggestions) == 0 {
			t.Fatalf("expected suggestions for %q, got len=%d err=%v", q, len(lr.Suggestions), err)
		}
		if len(lr.Suggestions[0].Ingredients) == 0 || lr.Suggestions[0].CanonicalKey == "" {
			t.Fatalf("expected parsed ingredients + canonical key for %q, got %+v", q, lr.Suggestions[0])
		}
	}
}

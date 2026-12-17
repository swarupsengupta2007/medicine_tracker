package api

import (
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/swarup/medicine_tracker/backend/internal/ai"
	"golang.org/x/image/tiff"
)

func TestAISettingsAndImageExtractionWithCatalogEnrichment(t *testing.T) {
	// Mock OpenAI vision endpoint returning Brand + Expiry + Batch without ingredients.
	mockVision := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"{\"brand_name\":\"Dolo 650\",\"manufacturer\":\"Micro Labs\",\"dosage_form\":\"Tablet\",\"default_unit\":\"tablets\",\"pack_size\":15,\"remaining_quantity\":11,\"suggested_category\":\"\",\"expiry\":\"EXP AUG 27\",\"batch_number\":\"DL99\",\"barcode\":\"\",\"ingredients\":[],\"notes\":\"11 of 15 remaining\",\"confidence\":\"high\"}"}}]}`))
	}))
	defer mockVision.Close()

	router := newTestRouter(t)

	// 1. Setup admin user.
	setupBody, _ := json.Marshal(map[string]string{
		"username":     "admin",
		"display_name": "Admin",
		"password":     "supersecret123",
	})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/setup", bytes.NewReader(setupBody))
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("setup failed: %d", rec.Code)
	}
	adminCookie := rec.Result().Cookies()[0]

	// 2. Seed Indian catalog CSV so Dolo 650 enriches missing composition/category.
	var csvBuf bytes.Buffer
	mwCSV := multipart.NewWriter(&csvBuf)
	partCSV, _ := mwCSV.CreateFormFile("file", "mini.csv")
	_, _ = partCSV.Write([]byte("brand_name,composition_raw,manufacturer,dosage_form,pack_size,suggested_category,barcode\nDolo 650,Paracetamol (650mg),Micro Labs Ltd,Tablet,15 tablets,Pain & Fever,\n"))
	_ = mwCSV.Close()
	impReq := httptest.NewRequest(http.MethodPost, "/api/v1/admin/catalog/import", &csvBuf)
	impReq.Header.Set("Content-Type", mwCSV.FormDataContentType())
	impReq.AddCookie(adminCookie)
	impRec := httptest.NewRecorder()
	router.ServeHTTP(impRec, impReq)
	if impRec.Code != http.StatusOK {
		t.Fatalf("catalog import failed: %d %s", impRec.Code, impRec.Body.String())
	}

	// 3. Verify GET /admin/ai/settings returns all 7 API providers + 5 ACP CLIs.
	getReq := httptest.NewRequest(http.MethodGet, "/api/v1/admin/ai/settings", nil)
	getReq.AddCookie(adminCookie)
	getRec := httptest.NewRecorder()
	router.ServeHTTP(getRec, getReq)
	if getRec.Code != http.StatusOK {
		t.Fatalf("GET ai settings failed: %d %s", getRec.Code, getRec.Body.String())
	}
	var payload ai.SettingsPayload
	if err := json.Unmarshal(getRec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode ai settings: %v", err)
	}
	if len(payload.APICatalog) != 7 || len(payload.ACPCatalog) != 5 {
		t.Fatalf("expected 7 API + 5 ACP providers, got %d API + %d ACP", len(payload.APICatalog), len(payload.ACPCatalog))
	}

	// 4. Configure OpenAI provider pointing to mockVision via PATCH /admin/ai/settings.
	patchBody, _ := json.Marshal(map[string]any{
		"active_section":      "api",
		"active_api_provider": "openai",
		"api_providers": map[string]any{
			"openai": map[string]any{
				"enabled":  true,
				"base_url": mockVision.URL,
				"api_key":  "sk-mock-secret-9999",
				"model":    "gpt-5.4-nano",
			},
		},
	})
	patchReq := httptest.NewRequest(http.MethodPatch, "/api/v1/admin/ai/settings", bytes.NewReader(patchBody))
	patchReq.AddCookie(adminCookie)
	patchRec := httptest.NewRecorder()
	router.ServeHTTP(patchRec, patchReq)
	if patchRec.Code != http.StatusOK {
		t.Fatalf("PATCH ai settings failed: %d %s", patchRec.Code, patchRec.Body.String())
	}
	var afterPatch ai.SettingsPayload
	_ = json.Unmarshal(patchRec.Body.Bytes(), &afterPatch)
	if afterPatch.APIProviders[ai.APIOpenAI].APIKey != "" || !afterPatch.APIProviders[ai.APIOpenAI].HasAPIKey {
		t.Fatalf("expected masked secret on PATCH response, got %+v", afterPatch.APIProviders[ai.APIOpenAI])
	}

	// 5. Run live test endpoint against mockVision.
	testBody, _ := json.Marshal(map[string]string{"section": "api", "provider": "openai"})
	testReq := httptest.NewRequest(http.MethodPost, "/api/v1/admin/ai/test", bytes.NewReader(testBody))
	testReq.AddCookie(adminCookie)
	testRec := httptest.NewRecorder()
	router.ServeHTTP(testRec, testReq)
	if testRec.Code != http.StatusOK {
		t.Fatalf("POST ai test failed: %d", testRec.Code)
	}
	var outcome ai.TestOutcome
	_ = json.Unmarshal(testRec.Body.Bytes(), &outcome)
	if !outcome.OK {
		t.Fatalf("expected AI test outcome OK, got %+v", outcome)
	}

	// 6. Upload a real TIFF medicine scan to POST /api/v1/lookup/image and verify extraction + catalog enrichment.
	img := image.NewRGBA(image.Rect(0, 0, 120, 80))
	img.Set(10, 10, color.RGBA{R: 15, G: 118, B: 110, A: 255})
	var tiffBuf bytes.Buffer
	if err := tiff.Encode(&tiffBuf, img, nil); err != nil {
		t.Fatalf("encode TIFF: %v", err)
	}

	var uploadBody bytes.Buffer
	mwImg := multipart.NewWriter(&uploadBody)
	fw, _ := mwImg.CreateFormFile("files", "blister_scan.tiff")
	_, _ = fw.Write(tiffBuf.Bytes())
	_ = mwImg.Close()

	upReq := httptest.NewRequest(http.MethodPost, "/api/v1/lookup/image", &uploadBody)
	upReq.Header.Set("Content-Type", mwImg.FormDataContentType())
	upReq.AddCookie(adminCookie)
	upRec := httptest.NewRecorder()
	router.ServeHTTP(upRec, upReq)
	if upRec.Code != http.StatusOK {
		t.Fatalf("lookup/image failed: %d %s", upRec.Code, upRec.Body.String())
	}

	var ext ai.ExtractionResult
	if err := json.Unmarshal(upRec.Body.Bytes(), &ext); err != nil {
		t.Fatalf("decode extraction response: %v", err)
	}
	if !ext.CatalogMatched || ext.BrandName != "Dolo 650" || ext.Expiry != "08/2027" || ext.BatchNumber != "DL99" {
		t.Fatalf("unexpected extraction result: %+v", ext)
	}
	if ext.PackSize != 15 || ext.RemainingQuantity == nil || *ext.RemainingQuantity != 11 {
		t.Fatalf("expected pack_size 15 and remaining_quantity 11, got pack=%v rem=%v", ext.PackSize, ext.RemainingQuantity)
	}
	if ext.SuggestedCategory != "Pain & Fever" || ext.CanonicalKey != "paracetamol:650mg" {
		t.Fatalf("expected catalog enrichment of category/composition, got %+v", ext)
	}

	// 7. Verify RBAC: create a viewer user and confirm 403 Forbidden on admin AI config and image lookup.
	createViewer, _ := json.Marshal(map[string]string{
		"username":     "viewer1",
		"display_name": "Viewer",
		"password":     "viewerpass123",
		"role":         "viewer",
	})
	cvReq := httptest.NewRequest(http.MethodPost, "/api/v1/users", bytes.NewReader(createViewer))
	cvReq.AddCookie(adminCookie)
	cvRec := httptest.NewRecorder()
	router.ServeHTTP(cvRec, cvReq)
	if cvRec.Code != http.StatusCreated {
		t.Fatalf("create viewer failed: %d %s", cvRec.Code, cvRec.Body.String())
	}
	loginBody, _ := json.Marshal(map[string]string{"username": "viewer1", "password": "viewerpass123"})
	lvReq := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", bytes.NewReader(loginBody))
	lvRec := httptest.NewRecorder()
	router.ServeHTTP(lvRec, lvReq)
	if lvRec.Code != http.StatusOK || len(lvRec.Result().Cookies()) == 0 {
		t.Fatalf("viewer login failed: %d", lvRec.Code)
	}
	viewerCookie := lvRec.Result().Cookies()[0]

	for _, tc := range []struct {
		method string
		path   string
	}{
		{http.MethodGet, "/api/v1/admin/ai/settings"},
		{http.MethodPatch, "/api/v1/admin/ai/settings"},
		{http.MethodPost, "/api/v1/admin/ai/test"},
		{http.MethodPost, "/api/v1/admin/ai/models"},
		{http.MethodPost, "/api/v1/lookup/image"},
	} {
		r := httptest.NewRequest(tc.method, tc.path, nil)
		r.AddCookie(viewerCookie)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		if w.Code != http.StatusForbidden {
			t.Fatalf("expected 403 for viewer on %s %s, got %d", tc.method, tc.path, w.Code)
		}
	}

	// 8. Verify non-Codex POST /admin/ai/models request returns clean JSON outcome without error.
	probeModelsBody, _ := json.Marshal(map[string]any{
		"section":  "acp",
		"provider": "grok",
	})
	pmReq := httptest.NewRequest(http.MethodPost, "/api/v1/admin/ai/models", bytes.NewReader(probeModelsBody))
	pmReq.AddCookie(adminCookie)
	pmRec := httptest.NewRecorder()
	router.ServeHTTP(pmRec, pmReq)
	if pmRec.Code != http.StatusOK {
		t.Fatalf("POST /admin/ai/models returned %d: %s", pmRec.Code, pmRec.Body.String())
	}
	var pmOutcome ai.TestOutcome
	if err := json.Unmarshal(pmRec.Body.Bytes(), &pmOutcome); err != nil {
		t.Fatalf("decode probe models response: %v", err)
	}
	if pmOutcome.OK || pmOutcome.Provider != "grok" {
		t.Fatalf("unexpected non-Codex probe models outcome: %+v", pmOutcome)
	}
}

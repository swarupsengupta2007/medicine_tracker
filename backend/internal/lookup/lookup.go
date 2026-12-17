package lookup

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/swarup/medicine_tracker/backend/internal/config"
	"github.com/swarup/medicine_tracker/backend/internal/model"
)

var (
	parenStrengthRe = regexp.MustCompile(`^(.*?)\s*\(([^()]+)\)\s*$`)
	tailStrengthRe  = regexp.MustCompile(`^(.*?)\s+(\d+(?:\.\d+)?\s*(?:mg|mcg|g|ml|iu|%|w/w|w/v)(?:\s*/\s*\d*(?:\.\d+)?\s*(?:ml|g))?)$`)
)

// Suggestion represents a resolved product/composition candidate from household cache, FTS5 catalog, or LLM.
type Suggestion struct {
	Source            string                  `json:"source"` // household | catalog | llm
	ProductID         int64                   `json:"product_id,omitempty"`
	BrandName         string                  `json:"brand_name"`
	DosageForm        string                  `json:"dosage_form,omitempty"`
	DefaultUnit       string                  `json:"default_unit,omitempty"`
	SuggestedCategory string                  `json:"suggested_category,omitempty"`
	CompositionRaw    string                  `json:"composition_raw,omitempty"`
	Ingredients       []model.IngredientInput `json:"ingredients"`
	CanonicalKey      string                  `json:"canonical_key,omitempty"`
	DisplayName       string                  `json:"display_name,omitempty"`
	Barcode           string                  `json:"barcode,omitempty"`
}

// Response aggregates parsed barcode info and local lookup matches.
type Response struct {
	Query       string        `json:"query"`
	GS1         model.GS1Data `json:"gs1"`
	Suggestions []Suggestion  `json:"suggestions"`
	LLMReady    bool          `json:"llm_ready"`
}

// Service performs hybrid local + LLM medicine composition resolution.
type Service struct {
	db         *sql.DB
	cfg        config.Config
	httpClient *http.Client
}

// NewService constructs a lookup Service.
func NewService(db *sql.DB, cfg config.Config) *Service {
	return &Service{
		db:  db,
		cfg: cfg,
		httpClient: &http.Client{
			Timeout: 25 * time.Second,
		},
	}
}

// Search resolves local household products and imported Indian catalog drugs by text query and/or barcode.
func (s *Service) Search(ctx context.Context, query string, barcodeRaw string) (Response, error) {
	gs1 := model.ParseGS1Barcode(barcodeRaw)
	resp := Response{
		Query:    strings.TrimSpace(query),
		GS1:      gs1,
		LLMReady: s.IsLLMConfigured(),
	}

	seenKeys := make(map[string]struct{})

	// 1. Exact barcode match in household products.
	if gs1.Barcode != "" {
		rows, err := s.db.QueryContext(ctx, `
			SELECT p.id, p.brand_name, p.dosage_form, p.default_unit, p.barcode,
			       c.name, cg.canonical_key, cg.display_name, cg.id
			FROM products p
			JOIN composition_groups cg ON cg.id = p.composition_group_id
			JOIN categories c ON c.id = cg.category_id
			WHERE p.barcode = ?
			LIMIT 5
		`, gs1.Barcode)
		if err != nil {
			return resp, err
		}
		if err := s.collectHouseholdRows(ctx, rows, &resp.Suggestions, seenKeys); err != nil {
			return resp, err
		}
	}

	// 2. Household products prefix/substring match.
	q := strings.TrimSpace(query)
	if q != "" {
		likePattern := "%" + strings.ToLower(q) + "%"
		rows, err := s.db.QueryContext(ctx, `
			SELECT p.id, p.brand_name, p.dosage_form, p.default_unit, COALESCE(p.barcode, ''),
			       c.name, cg.canonical_key, cg.display_name, cg.id
			FROM products p
			JOIN composition_groups cg ON cg.id = p.composition_group_id
			JOIN categories c ON c.id = cg.category_id
			WHERE p.brand_norm LIKE ? OR cg.display_name LIKE ?
			ORDER BY p.brand_name ASC
			LIMIT 10
		`, likePattern, likePattern)
		if err != nil {
			return resp, err
		}
		if err := s.collectHouseholdRows(ctx, rows, &resp.Suggestions, seenKeys); err != nil {
			return resp, err
		}

		// 3. Local Indian drug catalog FTS5 match.
		ftsQuery := buildFTSPrefixQuery(q)
		if ftsQuery != "" {
			catRows, err := s.db.QueryContext(ctx, `
				SELECT d.brand_name, d.composition_raw, d.dosage_form, d.suggested_category, d.barcode
				FROM catalog_drugs_fts f
				JOIN catalog_drugs d ON d.id = f.rowid
				WHERE catalog_drugs_fts MATCH ?
				ORDER BY bm25(catalog_drugs_fts)
				LIMIT 12
			`, ftsQuery)
			if err != nil {
				return resp, err
			}
			defer catRows.Close()

			for catRows.Next() {
				var brand, compRaw, form, cat, bc string
				if err := catRows.Scan(&brand, &compRaw, &form, &cat, &bc); err != nil {
					return resp, err
				}
				ings := ParseCompositionRaw(compRaw)
				canonKey, dispName, _, _ := model.CanonicalizeComposition(ings)
				dedup := "cat:" + strings.ToLower(brand) + ":" + canonKey
				if _, exists := seenKeys[dedup]; exists {
					continue
				}
				seenKeys[dedup] = struct{}{}

				resp.Suggestions = append(resp.Suggestions, Suggestion{
					Source:            "catalog",
					BrandName:         brand,
					DosageForm:        form,
					SuggestedCategory: cat,
					CompositionRaw:    compRaw,
					Ingredients:       ings,
					CanonicalKey:      canonKey,
					DisplayName:       dispName,
					Barcode:           bc,
				})
			}
			if err := catRows.Err(); err != nil {
				return resp, err
			}
		}
	}

	return resp, nil
}

func (s *Service) collectHouseholdRows(ctx context.Context, rows *sql.Rows, out *[]Suggestion, seen map[string]struct{}) error {
	type pendingRow struct {
		item    Suggestion
		groupID int64
	}
	var pending []pendingRow

	for rows.Next() {
		var item Suggestion
		var groupID int64
		item.Source = "household"
		if err := rows.Scan(
			&item.ProductID,
			&item.BrandName,
			&item.DosageForm,
			&item.DefaultUnit,
			&item.Barcode,
			&item.SuggestedCategory,
			&item.CanonicalKey,
			&item.DisplayName,
			&groupID,
		); err != nil {
			rows.Close()
			return err
		}
		pending = append(pending, pendingRow{item: item, groupID: groupID})
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()

	for _, p := range pending {
		ings, err := s.loadGroupIngredients(ctx, p.groupID)
		if err != nil {
			return err
		}
		p.item.Ingredients = ings

		dedup := "hh:" + strings.ToLower(p.item.BrandName) + ":" + p.item.CanonicalKey
		if _, exists := seen[dedup]; exists {
			continue
		}
		seen[dedup] = struct{}{}
		*out = append(*out, p.item)
	}
	return nil
}

func (s *Service) loadGroupIngredients(ctx context.Context, groupID int64) ([]model.IngredientInput, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT ingredient_name, strength
		FROM composition_ingredients
		WHERE composition_group_id = ?
		ORDER BY sort_order ASC, id ASC
	`, groupID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []model.IngredientInput
	for rows.Next() {
		var ing model.IngredientInput
		if err := rows.Scan(&ing.Name, &ing.Strength); err != nil {
			return nil, err
		}
		out = append(out, ing)
	}
	return out, rows.Err()
}

// IsLLMConfigured reports whether an OpenAI-compatible LLM endpoint and model are available.
func (s *Service) IsLLMConfigured() bool {
	base, _, mdl := s.llmSettings()
	return base != "" && mdl != ""
}

func (s *Service) llmSettings() (baseURL, apiKey, modelName string) {
	baseURL = strings.TrimRight(s.cfg.LLMBaseURL, "/")
	apiKey = s.cfg.LLMAPIKey
	modelName = s.cfg.LLMModel

	// Allow admin DB overrides in system_settings.
	_ = s.db.QueryRow(`SELECT value FROM system_settings WHERE key = 'llm_base_url'`).Scan(&baseURL)
	_ = s.db.QueryRow(`SELECT value FROM system_settings WHERE key = 'llm_api_key'`).Scan(&apiKey)
	_ = s.db.QueryRow(`SELECT value FROM system_settings WHERE key = 'llm_model'`).Scan(&modelName)
	return strings.TrimRight(strings.TrimSpace(baseURL), "/"), strings.TrimSpace(apiKey), strings.TrimSpace(modelName)
}

// SuggestWithLLM queries the configured OpenAI-compatible endpoint to resolve an Indian brand's composition.
func (s *Service) SuggestWithLLM(ctx context.Context, brandQuery string, categories []string) (Suggestion, error) {
	baseURL, apiKey, modelName := s.llmSettings()
	if baseURL == "" || modelName == "" {
		return Suggestion{}, errors.New("LLM lookup is not configured (set LLM_BASE_URL and LLM_MODEL or configure in Admin Settings)")
	}

	catList := strings.Join(categories, ", ")
	prompt := fmt.Sprintf(
		`Identify the active pharmaceutical ingredients, exact strengths, dosage form, and best matching category for the Indian medicine brand "%s".
Return ONLY valid JSON matching this schema:
{"brand_name":"string","dosage_form":"Tablet|Capsule|Syrup|Drops|Ointment|Inhaler|Other","default_unit":"tablets|capsules|ml|bottles|tubes|sachets","suggested_category":"one of [%s]","ingredients":[{"name":"Generic Name","strength":"e.g. 650mg"}]}`,
		strings.TrimSpace(brandQuery),
		catList,
	)

	reqBody := map[string]any{
		"model": modelName,
		"temperature": 0.1,
		"response_format": map[string]string{"type": "json_object"},
		"messages": []map[string]string{
			{"role": "system", "content": "You are a clinical pharmacology assistant specializing in Indian pharmaceutical brands. Output strict JSON only."},
			{"role": "user", "content": prompt},
		},
	}

	rawReq, err := json.Marshal(reqBody)
	if err != nil {
		return Suggestion{}, err
	}

	endpoint := baseURL + "/chat/completions"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(rawReq))
	if err != nil {
		return Suggestion{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	if apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+apiKey)
	}

	res, err := s.httpClient.Do(req)
	if err != nil {
		return Suggestion{}, fmt.Errorf("call LLM endpoint: %w", err)
	}
	defer res.Body.Close()

	bodyBytes, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil {
		return Suggestion{}, err
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return Suggestion{}, fmt.Errorf("LLM returned HTTP %d: %s", res.StatusCode, strings.TrimSpace(string(bodyBytes)))
	}

	var chatResp struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(bodyBytes, &chatResp); err != nil {
		return Suggestion{}, fmt.Errorf("decode LLM response: %w", err)
	}
	if len(chatResp.Choices) == 0 {
		return Suggestion{}, errors.New("LLM returned empty choices")
	}

	content := strings.TrimSpace(chatResp.Choices[0].Message.Content)
	content = strings.TrimPrefix(content, "```json")
	content = strings.TrimPrefix(content, "```")
	content = strings.TrimSuffix(content, "```")
	content = strings.TrimSpace(content)

	var parsed Suggestion
	if err := json.Unmarshal([]byte(content), &parsed); err != nil {
		return Suggestion{}, fmt.Errorf("parse LLM JSON payload: %w", err)
	}
	parsed.Source = "llm"
	if parsed.BrandName == "" {
		parsed.BrandName = strings.TrimSpace(brandQuery)
	}
	if canonKey, dispName, _, err := model.CanonicalizeComposition(parsed.Ingredients); err == nil {
		parsed.CanonicalKey = canonKey
		parsed.DisplayName = dispName
	}
	return parsed, nil
}

// ParseCompositionRaw splits Indian catalog strings like "Amoxycillin (500mg) + Clavulanic Acid (125mg)".
func ParseCompositionRaw(raw string) []model.IngredientInput {
	parts := strings.Split(raw, "+")
	out := make([]model.IngredientInput, 0, len(parts))
	for _, p := range parts {
		part := strings.TrimSpace(p)
		if part == "" {
			continue
		}
		if m := parenStrengthRe.FindStringSubmatch(part); len(m) == 3 {
			out = append(out, model.IngredientInput{
				Name:     strings.TrimSpace(m[1]),
				Strength: model.NormalizeStrength(m[2]),
			})
			continue
		}
		if m := tailStrengthRe.FindStringSubmatch(strings.ToLower(part)); len(m) == 3 {
			nameLen := len(strings.TrimSpace(m[1]))
			origName := strings.TrimSpace(part[:nameLen])
			out = append(out, model.IngredientInput{
				Name:     origName,
				Strength: model.NormalizeStrength(m[2]),
			})
			continue
		}
		out = append(out, model.IngredientInput{Name: part})
	}
	return out
}

func buildFTSPrefixQuery(raw string) string {
	tokens := strings.Fields(strings.ToLower(raw))
	safe := make([]string, 0, len(tokens))
	for _, tok := range tokens {
		cleaned := strings.Map(func(r rune) rune {
			if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
				return r
			}
			return -1
		}, tok)
		if cleaned != "" {
			safe = append(safe, cleaned+"*")
		}
	}
	return strings.Join(safe, " ")
}

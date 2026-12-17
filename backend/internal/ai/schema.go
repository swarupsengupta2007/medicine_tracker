package ai

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"

	"github.com/swarup/medicine_tracker/backend/internal/model"
)

// MedicineExtractionJSONSchema returns the strict JSON schema used by Codex/Claude structured outputs.
func MedicineExtractionJSONSchema() map[string]any {
	return map[string]any{
		"type":                 "object",
		"additionalProperties": false,
		"required": []string{
			"brand_name",
			"manufacturer",
			"dosage_form",
			"default_unit",
			"pack_size",
			"remaining_quantity",
			"suggested_category",
			"expiry",
			"batch_number",
			"barcode",
			"ingredients",
			"notes",
			"confidence",
		},
		"properties": map[string]any{
			"brand_name": map[string]any{"type": "string"},
			"manufacturer": map[string]any{"type": "string"},
			"dosage_form": map[string]any{
				"type": "string",
				"enum": []string{"Tablet", "Capsule", "Syrup", "Drops", "Ointment", "Inhaler", "Other"},
			},
			"default_unit": map[string]any{
				"type": "string",
				"enum": []string{"tablets", "capsules", "ml", "bottles", "tubes", "sachets", "units"},
			},
			"pack_size": map[string]any{"type": "number"},
			"remaining_quantity": map[string]any{
				"type": []string{"number", "null"},
			},
			"suggested_category": map[string]any{"type": "string"},
			"expiry":             map[string]any{"type": "string"},
			"batch_number":       map[string]any{"type": "string"},
			"barcode":            map[string]any{"type": "string"},
			"ingredients": map[string]any{
				"type": "array",
				"items": map[string]any{
					"type":                 "object",
					"additionalProperties": false,
					"required":             []string{"name", "strength"},
					"properties": map[string]any{
						"name":     map[string]any{"type": "string"},
						"strength": map[string]any{"type": "string"},
					},
				},
			},
			"notes": map[string]any{"type": "string"},
			"confidence": map[string]any{
				"type": "string",
				"enum": []string{"high", "medium", "low"},
			},
		},
	}
}

// BuildImageExtractionPrompt constructs the multimodal extraction prompt for blister packs, boxes, or PDFs.
func BuildImageExtractionPrompt(categories []string) string {
	catList := strings.Join(categories, ", ")
	if catList == "" {
		catList = "Pain & Fever, Stomach & Digestion, Antibiotics, Allergy & Cold, Supplements & Vitamins, Skin & Topical, Eye & Ear, First Aid, Chronic / Daily, Other"
	}
	return fmt.Sprintf(`Examine the provided medicine blister pack, box, bottle label, or prescription document carefully.
Extract ALL legible pharmaceutical metadata into a single strict JSON object matching this exact schema (no markdown, no explanation):
{
  "brand_name": "string (empty if not visible)",
  "manufacturer": "string (empty if unknown)",
  "dosage_form": "Tablet|Capsule|Syrup|Drops|Ointment|Inhaler|Other",
  "default_unit": "tablets|capsules|ml|bottles|tubes|sachets|units",
  "pack_size": 10,
  "remaining_quantity": "integer/number or null (count of intact, unopened tablets/capsules visibly remaining in the strip(s); null if not visually countable)",
  "suggested_category": "exact match from [%s]",
  "expiry": "MM/YYYY (convert EXP AUG 2027, 08/27, or 2027-08 into MM/YYYY; empty if absent)",
  "batch_number": "string (from B.No / Batch / Lot; empty if absent)",
  "barcode": "string (digits if printed cleanly; empty if absent)",
  "ingredients": [{"name": "Generic salt/ingredient", "strength": "e.g. 650mg or 120mg/5ml"}],
  "notes": "brief printed storage/usage note, plus strip count summary if partially used",
  "confidence": "high|medium|low"
}
Rules:
- Read embossed or dot-matrix EXP dates carefully (never confuse Mfg Date with Exp Date).
- Separate combined strengths into separate ingredient objects (e.g. Amoxycillin 500mg + Clavulanic Acid 125mg).
- For syrups/bottles, set pack_size to bottle volume (e.g. 100) and default_unit to "ml".
- For tablet/capsule blister strips:
  * Set pack_size to the standard full strip/pack size if printed or clearly inferable from the full grid (e.g. 10 or 15).
  * Carefully count every intact, unopened blister pocket/tablet visibly remaining for remaining_quantity. Ignore torn/popped/empty foil holes, crushed empty bubbles, or cut-off portions. Set 0 if all visible pockets are punctured/empty.
  * If multiple photos show the front and back of the SAME strip, count that strip's remaining tablets once (using whichever angle clearly shows the pockets).
  * If individual blister pockets/tablets are NOT visibly countable (e.g., closed cardboard carton, opaque bottle, or PDF/text prescription), set remaining_quantity to null instead of guessing.
- Return ONLY the raw JSON object.`, catList)
}

// BuildTextLookupPrompt constructs the structured brand resolution prompt for text-only lookup.
func BuildTextLookupPrompt(brandQuery string, categories []string) string {
	catList := strings.Join(categories, ", ")
	return fmt.Sprintf(`Identify the active pharmaceutical ingredients, exact strengths, dosage form, pack size, and best matching category for the medicine brand "%s".
Return ONLY a valid JSON object matching this schema (no markdown):
{
  "brand_name": "string",
  "manufacturer": "string",
  "dosage_form": "Tablet|Capsule|Syrup|Drops|Ointment|Inhaler|Other",
  "default_unit": "tablets|capsules|ml|bottles|tubes|sachets|units",
  "pack_size": 10,
  "remaining_quantity": null,
  "suggested_category": "one of [%s]",
  "expiry": "",
  "batch_number": "",
  "barcode": "",
  "ingredients": [{"name": "Generic Name", "strength": "e.g. 650mg"}],
  "notes": "",
  "confidence": "high|medium|low"
}`, strings.TrimSpace(brandQuery), catList)
}

var (
	monthWordMap = map[string]int{
		"jan": 1, "january": 1, "feb": 2, "february": 2, "mar": 3, "march": 3,
		"apr": 4, "april": 4, "may": 5, "jun": 6, "june": 6, "jul": 7, "july": 7,
		"aug": 8, "august": 8, "sep": 9, "sept": 9, "september": 9,
		"oct": 10, "october": 10, "nov": 11, "november": 11, "dec": 12, "december": 12,
	}
	reMonthNameYear = regexp.MustCompile(`(?i)\b([a-z]{3,9})[\s\-/.,]+(\d{2,4})\b`)
	reMMYYYY        = regexp.MustCompile(`\b(0?[1-9]|1[0-2])[\s/\-.]+(20\d{2}|\d{2})\b`)
	reYYYYMM        = regexp.MustCompile(`\b(20\d{2})[\s/\-.]+(0?[1-9]|1[0-2])(?:[\s/\-.]+\d{1,2})?\b`)
)

// NormalizeExpiryDisplay coerces common printed expiry formats ("AUG 2027", "08/27", "2027-08") into "MM/YYYY".
func NormalizeExpiryDisplay(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if ym, err := model.NormalizeExpiryYM(s); err == nil {
		if parts := strings.Split(ym, "-"); len(parts) == 2 {
			return parts[1] + "/" + parts[0]
		}
	}
	if m := reYYYYMM.FindStringSubmatch(s); len(m) == 3 {
		mo, _ := strconv.Atoi(m[2])
		if mo >= 1 && mo <= 12 {
			return fmt.Sprintf("%02d/%s", mo, m[1])
		}
	}
	if m := reMonthNameYear.FindStringSubmatch(s); len(m) == 3 {
		if mo, ok := monthWordMap[strings.ToLower(m[1])]; ok {
			yr := m[2]
			if len(yr) == 2 {
				yr = "20" + yr
			}
			return fmt.Sprintf("%02d/%s", mo, yr)
		}
	}
	if m := reMMYYYY.FindStringSubmatch(s); len(m) == 3 {
		mo, _ := strconv.Atoi(m[1])
		yr := m[2]
		if len(yr) == 2 {
			yr = "20" + yr
		}
		if mo >= 1 && mo <= 12 {
			return fmt.Sprintf("%02d/%s", mo, yr)
		}
	}
	return s
}

type rawExtractionEnvelope struct {
	BrandName         string `json:"brand_name"`
	Manufacturer      string `json:"manufacturer"`
	DosageForm        string `json:"dosage_form"`
	DefaultUnit       string `json:"default_unit"`
	PackSize          any    `json:"pack_size"`
	RemainingQuantity any    `json:"remaining_quantity"`
	SuggestedCategory string `json:"suggested_category"`
	Expiry            string `json:"expiry"`
	BatchNumber       string `json:"batch_number"`
	Barcode           string `json:"barcode"`
	CompositionRaw    string `json:"composition_raw"`
	Ingredients       []struct {
		Name     string `json:"name"`
		Strength string `json:"strength"`
	} `json:"ingredients"`
	Notes      string `json:"notes"`
	Confidence string `json:"confidence"`
}

// ParseExtractionJSON extracts and normalizes the JSON object from possibly fenced LLM/ACP text output.
func ParseExtractionJSON(rawText string) (ExtractionResult, error) {
	cleaned := extractJSONObject(rawText)
	if cleaned == "" {
		return ExtractionResult{}, fmt.Errorf("model output did not contain a JSON object")
	}

	var env rawExtractionEnvelope
	if err := json.Unmarshal([]byte(cleaned), &env); err != nil {
		return ExtractionResult{}, fmt.Errorf("parse JSON payload: %w", err)
	}

	ings := make([]model.IngredientInput, 0, len(env.Ingredients))
	for _, ing := range env.Ingredients {
		name := strings.TrimSpace(ing.Name)
		if name == "" {
			continue
		}
		ings = append(ings, model.IngredientInput{
			Name:     name,
			Strength: model.NormalizeStrength(ing.Strength),
		})
	}
	if len(ings) == 0 && strings.TrimSpace(env.CompositionRaw) != "" {
		for _, part := range strings.Split(env.CompositionRaw, "+") {
			p := strings.TrimSpace(part)
			if p != "" {
				ings = append(ings, model.IngredientInput{Name: p})
			}
		}
	}

	out := ExtractionResult{
		BrandName:         strings.TrimSpace(env.BrandName),
		Manufacturer:      strings.TrimSpace(env.Manufacturer),
		DosageForm:        normalizeDosageFormValue(env.DosageForm),
		DefaultUnit:       normalizeUnitValue(env.DefaultUnit, env.DosageForm),
		PackSize:          parseFlexibleFloat(env.PackSize),
		RemainingQuantity: parseOptionalNonNegativeFloat(env.RemainingQuantity),
		SuggestedCategory: strings.TrimSpace(env.SuggestedCategory),
		Expiry:            NormalizeExpiryDisplay(env.Expiry),
		BatchNumber:       strings.TrimSpace(env.BatchNumber),
		Barcode:           strings.TrimSpace(env.Barcode),
		Ingredients:       ings,
		Notes:             strings.TrimSpace(env.Notes),
		Confidence:        strings.ToLower(strings.TrimSpace(env.Confidence)),
	}
	if canonKey, dispName, _, err := model.CanonicalizeComposition(out.Ingredients); err == nil {
		out.CanonicalKey = canonKey
		out.DisplayName = dispName
	}
	return out, nil
}

func extractJSONObject(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if strings.Contains(s, "```") {
		lines := strings.Split(s, "\n")
		var kept []string
		inFence := false
		for _, line := range lines {
			trimmed := strings.TrimSpace(line)
			if strings.HasPrefix(trimmed, "```") {
				inFence = !inFence
				continue
			}
			if inFence || len(kept) > 0 {
				kept = append(kept, line)
			}
		}
		if len(kept) > 0 {
			s = strings.TrimSpace(strings.Join(kept, "\n"))
		}
	}
	start := strings.IndexByte(s, '{')
	end := strings.LastIndexByte(s, '}')
	if start < 0 || end < start {
		return ""
	}
	candidate := s[start : end+1]
	if json.Valid([]byte(candidate)) {
		return candidate
	}
	// Walk balanced braces starting at the first '{' in case trailing text contained a stray '}'.
	depth := 0
	inStr := false
	escaped := false
	for i := start; i < len(s); i++ {
		c := s[i]
		if escaped {
			escaped = false
			continue
		}
		if c == '\\' && inStr {
			escaped = true
			continue
		}
		if c == '"' {
			inStr = !inStr
			continue
		}
		if inStr {
			continue
		}
		if c == '{' {
			depth++
		} else if c == '}' {
			depth--
			if depth == 0 {
				sub := s[start : i+1]
				if json.Valid([]byte(sub)) {
					return sub
				}
				break
			}
		}
	}
	return candidate
}

func parseNumericValue(v any) (float64, bool) {
	if v == nil {
		return 0, false
	}
	switch x := v.(type) {
	case float64:
		if !math.IsNaN(x) && !math.IsInf(x, 0) {
			return x, true
		}
	case string:
		trimmed := strings.TrimSpace(x)
		if trimmed == "" || strings.EqualFold(trimmed, "null") || strings.EqualFold(trimmed, "n/a") {
			return 0, false
		}
		fields := strings.Fields(trimmed)
		if len(fields) > 0 {
			cleaned := strings.TrimRight(fields[0], ",;abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ")
			if f, err := strconv.ParseFloat(cleaned, 64); err == nil && !math.IsNaN(f) && !math.IsInf(f, 0) {
				return f, true
			}
		}
	}
	return 0, false
}

func parseFlexibleFloat(v any) float64 {
	if f, ok := parseNumericValue(v); ok && f > 0 {
		return f
	}
	return 0
}

func parseOptionalNonNegativeFloat(v any) *float64 {
	if f, ok := parseNumericValue(v); ok && f >= 0 {
		val := f
		return &val
	}
	return nil
}

func normalizeDosageFormValue(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "tablet", "tablets":
		return "Tablet"
	case "capsule", "capsules":
		return "Capsule"
	case "syrup", "suspension", "solution", "liquid":
		return "Syrup"
	case "drops", "drop":
		return "Drops"
	case "ointment", "cream", "gel", "lotion":
		return "Ointment"
	case "inhaler", "spray", "nasal spray":
		return "Inhaler"
	case "":
		return ""
	default:
		if len(raw) == 0 {
			return ""
		}
		return strings.TrimSpace(raw)
	}
}

func normalizeUnitValue(raw, dosageForm string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "tablet", "tablets", "tab", "tabs":
		return "tablets"
	case "capsule", "capsules", "cap", "caps":
		return "capsules"
	case "ml":
		return "ml"
	case "bottle", "bottles":
		return "bottles"
	case "tube", "tubes":
		return "tubes"
	case "sachet", "sachets":
		return "sachets"
	case "unit", "units":
		return "units"
	}
	switch normalizeDosageFormValue(dosageForm) {
	case "Capsule":
		return "capsules"
	case "Syrup", "Drops":
		return "ml"
	case "Ointment":
		return "tubes"
	case "Tablet":
		return "tablets"
	}
	return ""
}

// ValidateExtraction ensures callers do not treat an empty payload as a successful decode.
func ValidateExtraction(res ExtractionResult) error {
	if res.BrandName == "" && len(res.Ingredients) == 0 && res.Expiry == "" && res.BatchNumber == "" {
		return errors.New("provider returned empty medicine fields")
	}
	return nil
}

package model

import (
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

var (
	spaceRe     = regexp.MustCompile(`\s+`)
	unitSpaceRe = regexp.MustCompile(`(\d)\s+([a-zA-Z%/]+)`)
	slashSpace  = regexp.MustCompile(`\s*/\s*`)
	gs1ParenRe  = regexp.MustCompile(`\((\d{2})\)([^()]+)`)
	digitsOnly  = regexp.MustCompile(`^\d+$`)
)

// NormalizeIngredientName trims and lowercases an active ingredient name.
func NormalizeIngredientName(name string) string {
	trimmed := strings.TrimSpace(strings.ToLower(name))
	return spaceRe.ReplaceAllString(trimmed, " ")
}

// NormalizeStrength normalizes strength formatting (e.g. "650 mg" -> "650mg").
func NormalizeStrength(strength string) string {
	s := strings.TrimSpace(strings.ToLower(strength))
	s = spaceRe.ReplaceAllString(s, " ")
	s = slashSpace.ReplaceAllString(s, "/")
	s = unitSpaceRe.ReplaceAllString(s, "$1$2")
	return s
}

// CanonicalizeComposition builds a deterministic canonical key and human-readable display name
// for an exact ingredient+strength set. Combination drugs are sorted alphabetically by ingredient.
func CanonicalizeComposition(ingredients []IngredientInput) (canonicalKey string, displayName string, normalized []IngredientInput, err error) {
	type normItem struct {
		nameNorm     string
		strengthNorm string
		displayPart  string
	}

	items := make([]normItem, 0, len(ingredients))
	for _, ing := range ingredients {
		nameNorm := NormalizeIngredientName(ing.Name)
		if nameNorm == "" {
			continue
		}
		strengthNorm := NormalizeStrength(ing.Strength)
		cleanName := spaceRe.ReplaceAllString(strings.TrimSpace(ing.Name), " ")
		displayPart := cleanName
		if strengthNorm != "" {
			displayPart = cleanName + " " + strengthNorm
		}
		items = append(items, normItem{
			nameNorm:     nameNorm,
			strengthNorm: strengthNorm,
			displayPart:  displayPart,
		})
	}

	if len(items) == 0 {
		return "", "", nil, errors.New("at least one active ingredient is required")
	}

	sort.Slice(items, func(i, j int) bool {
		if items[i].nameNorm == items[j].nameNorm {
			return items[i].strengthNorm < items[j].strengthNorm
		}
		return items[i].nameNorm < items[j].nameNorm
	})

	keyParts := make([]string, len(items))
	displayParts := make([]string, len(items))
	normalized = make([]IngredientInput, len(items))

	for i, item := range items {
		keyParts[i] = item.nameNorm + ":" + item.strengthNorm
		displayParts[i] = item.displayPart
		normalized[i] = IngredientInput{
			Name:     item.nameNorm,
			Strength: item.strengthNorm,
		}
	}

	return strings.Join(keyParts, "|"), strings.Join(displayParts, " + "), normalized, nil
}

// FormatCompositionRaw formats ingredients into canonical catalog CSV text
// (e.g. "Amoxicillin (500mg) + Clavulanic Acid (125mg)").
func FormatCompositionRaw(ingredients []IngredientInput) string {
	type item struct {
		nameNorm string
		strNorm  string
		part     string
	}
	items := make([]item, 0, len(ingredients))
	for _, ing := range ingredients {
		nameNorm := NormalizeIngredientName(ing.Name)
		if nameNorm == "" {
			continue
		}
		strNorm := NormalizeStrength(ing.Strength)
		cleanName := spaceRe.ReplaceAllString(strings.TrimSpace(ing.Name), " ")
		part := cleanName
		if strNorm != "" {
			part = cleanName + " (" + strNorm + ")"
		}
		items = append(items, item{nameNorm: nameNorm, strNorm: strNorm, part: part})
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].nameNorm == items[j].nameNorm {
			return items[i].strNorm < items[j].strNorm
		}
		return items[i].nameNorm < items[j].nameNorm
	})
	parts := make([]string, len(items))
	for i, it := range items {
		parts[i] = it.part
	}
	return strings.Join(parts, " + ")
}

// NormalizeExpiryYM parses MM/YYYY, M/YYYY, MM-YYYY, YYYY-MM, or YYYY/MM into canonical YYYY-MM.
func NormalizeExpiryYM(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", errors.New("expiry is required")
	}
	s = strings.ReplaceAll(s, "-", "/")
	parts := strings.Split(s, "/")
	if len(parts) != 2 {
		return "", fmt.Errorf("invalid expiry %q: expected MM/YYYY or YYYY-MM", raw)
	}

	var year, month int
	var err error
	if len(parts[0]) == 4 {
		year, err = strconv.Atoi(parts[0])
		if err != nil {
			return "", fmt.Errorf("invalid year in expiry %q", raw)
		}
		month, err = strconv.Atoi(parts[1])
		if err != nil {
			return "", fmt.Errorf("invalid month in expiry %q", raw)
		}
	} else {
		month, err = strconv.Atoi(parts[0])
		if err != nil {
			return "", fmt.Errorf("invalid month in expiry %q", raw)
		}
		year, err = strconv.Atoi(parts[1])
		if err != nil {
			return "", fmt.Errorf("invalid year in expiry %q", raw)
		}
	}

	if month < 1 || month > 12 {
		return "", fmt.Errorf("month out of range in expiry %q", raw)
	}
	if year < 2000 || year > 2100 {
		return "", fmt.Errorf("year out of range in expiry %q", raw)
	}

	return fmt.Sprintf("%04d-%02d", year, month), nil
}

// FormatExpiryMMYYYY converts YYYY-MM to MM/YYYY for display.
func FormatExpiryMMYYYY(ym string) string {
	parts := strings.Split(ym, "-")
	if len(parts) != 2 {
		return ym
	}
	return parts[1] + "/" + parts[0]
}

// ExpiryMonthEnd returns the final instant of the expiry month in UTC.
func ExpiryMonthEnd(ym string) (time.Time, error) {
	t, err := time.Parse("2006-01", ym)
	if err != nil {
		return time.Time{}, err
	}
	nextMonth := t.AddDate(0, 1, 0)
	return nextMonth.Add(-time.Second).UTC(), nil
}

// ClassifyExpiryState evaluates a YYYY-MM expiry against a reference time.
func ClassifyExpiryState(ym string, now time.Time) string {
	end, err := ExpiryMonthEnd(ym)
	if err != nil {
		return "ok"
	}
	if now.After(end) {
		return "expired"
	}
	daysLeft := end.Sub(now).Hours() / 24
	switch {
	case daysLeft <= 31:
		return "critical"
	case daysLeft <= 90:
		return "soon"
	default:
		return "ok"
	}
}

// GS1Data captures structured fields extracted from EAN/GS1 DataMatrix or QR barcodes.
type GS1Data struct {
	Raw         string `json:"raw"`
	Barcode     string `json:"barcode,omitempty"`
	ExpiryYM    string `json:"expiry_ym,omitempty"`
	BatchNumber string `json:"batch_number,omitempty"`
	IsGS1       bool   `json:"is_gs1"`
}

// ParseGS1Barcode parses standard EAN/GTIN barcodes as well as parenthesized or FNC1 GS1 strings.
func ParseGS1Barcode(raw string) GS1Data {
	trimmed := strings.TrimSpace(raw)
	result := GS1Data{Raw: trimmed}
	if trimmed == "" {
		return result
	}

	// Strip AIM symbology identifiers like ]d2 or ]Q3 if present.
	cleaned := trimmed
	for _, prefix := range []string{"]d2", "]Q3", "]C1"} {
		if strings.HasPrefix(cleaned, prefix) {
			cleaned = strings.TrimPrefix(cleaned, prefix)
			break
		}
	}

	// 1. Parenthesized human-readable GS1 format: (01)08901234567890(17)270800(10)ABC123
	matches := gs1ParenRe.FindAllStringSubmatch(cleaned, -1)
	if len(matches) > 0 {
		result.IsGS1 = true
		for _, m := range matches {
			applyGS1AI(&result, m[1], m[2])
		}
		return result
	}

	// 2. Raw GS1 DataMatrix / QR payload starting with 01 + 14-digit GTIN.
	if strings.HasPrefix(cleaned, "01") && len(cleaned) >= 16 && digitsOnly.MatchString(cleaned[2:16]) {
		result.IsGS1 = true
		result.Barcode = cleaned[2:16]
		rest := cleaned[16:]
		for len(rest) >= 2 {
			rest = strings.TrimPrefix(rest, "\x1d")
			if len(rest) < 2 {
				break
			}
			ai := rest[:2]
			rest = rest[2:]
			switch ai {
			case "17":
				if len(rest) >= 6 {
					applyGS1AI(&result, "17", rest[:6])
					rest = rest[6:]
				} else {
					rest = ""
				}
			case "10":
				if idx := strings.IndexByte(rest, '\x1d'); idx >= 0 {
					result.BatchNumber = rest[:idx]
					rest = rest[idx+1:]
				} else {
					result.BatchNumber = rest
					rest = ""
				}
			case "21":
				if idx := strings.IndexByte(rest, '\x1d'); idx >= 0 {
					rest = rest[idx+1:]
				} else {
					rest = ""
				}
			default:
				rest = ""
			}
		}
		return result
	}

	// 3. Plain barcode (EAN-13, UPC-A, etc.)
	result.Barcode = cleaned
	return result
}

func applyGS1AI(out *GS1Data, ai, val string) {
	switch ai {
	case "01":
		out.Barcode = strings.TrimSpace(val)
	case "17":
		if len(val) == 6 && digitsOnly.MatchString(val) {
			yy := val[0:2]
			mm := val[2:4]
			if ym, err := NormalizeExpiryYM("20" + yy + "-" + mm); err == nil {
				out.ExpiryYM = ym
			}
		}
	case "10":
		out.BatchNumber = strings.TrimSpace(val)
	}
}

package model

import (
	"testing"
	"time"
)

func TestCanonicalizeComposition(t *testing.T) {
	key1, disp1, _, err := CanonicalizeComposition([]IngredientInput{
		{Name: "Clavulanic Acid", Strength: "125 mg"},
		{Name: "Amoxicillin", Strength: "500 mg"},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	key2, _, _, err := CanonicalizeComposition([]IngredientInput{
		{Name: "amoxicillin", Strength: "500mg"},
		{Name: "clavulanic   acid", Strength: "125MG"},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if key1 != key2 {
		t.Fatalf("expected identical canonical keys, got %q vs %q", key1, key2)
	}
	if key1 != "amoxicillin:500mg|clavulanic acid:125mg" {
		t.Fatalf("unexpected canonical key: %q", key1)
	}
	if disp1 != "Amoxicillin 500mg + Clavulanic Acid 125mg" {
		t.Fatalf("unexpected display name: %q", disp1)
	}

	// Verify 650mg and 500mg stay distinct groups.
	k650, _, _, _ := CanonicalizeComposition([]IngredientInput{{Name: "Paracetamol", Strength: "650 mg"}})
	k500, _, _, _ := CanonicalizeComposition([]IngredientInput{{Name: "Paracetamol", Strength: "500 mg"}})
	if k650 == k500 {
		t.Fatalf("expected 650mg and 500mg to have distinct groups, got %q", k650)
	}
}

func TestNormalizeExpiryYM(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"08/2027", "2027-08"},
		{"8/2027", "2027-08"},
		{"2027-08", "2027-08"},
		{"08-2027", "2027-08"},
	}
	for _, tc := range cases {
		got, err := NormalizeExpiryYM(tc.in)
		if err != nil {
			t.Fatalf("NormalizeExpiryYM(%q) error: %v", tc.in, err)
		}
		if got != tc.want {
			t.Fatalf("NormalizeExpiryYM(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}

	if _, err := NormalizeExpiryYM("13/2027"); err == nil {
		t.Fatal("expected error for invalid month")
	}
}

func TestClassifyExpiryState(t *testing.T) {
	now := time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)
	if got := ClassifyExpiryState("2026-11", now); got != "expired" {
		t.Fatalf("expected expired, got %s", got)
	}
	if got := ClassifyExpiryState("2026-12", now); got != "critical" {
		t.Fatalf("expected critical, got %s", got)
	}
	if got := ClassifyExpiryState("2027-02", now); got != "soon" {
		t.Fatalf("expected soon, got %s", got)
	}
	if got := ClassifyExpiryState("2028-01", now); got != "ok" {
		t.Fatalf("expected ok, got %s", got)
	}
}

func TestParseGS1Barcode(t *testing.T) {
	paren := ParseGS1Barcode("(01)08901234567893(17)270800(10)B991")
	if !paren.IsGS1 || paren.Barcode != "08901234567893" || paren.ExpiryYM != "2027-08" || paren.BatchNumber != "B991" {
		t.Fatalf("unexpected paren GS1 parse: %+v", paren)
	}

	raw := ParseGS1Barcode("]d201089012345678931727080010LOT42")
	if !raw.IsGS1 || raw.Barcode != "08901234567893" || raw.ExpiryYM != "2027-08" || raw.BatchNumber != "LOT42" {
		t.Fatalf("unexpected raw GS1 parse: %+v", raw)
	}

	ean := ParseGS1Barcode("8901234567893")
	if ean.IsGS1 || ean.Barcode != "8901234567893" {
		t.Fatalf("unexpected plain EAN parse: %+v", ean)
	}
}

func TestFormatCompositionRaw(t *testing.T) {
	got := FormatCompositionRaw([]IngredientInput{
		{Name: "Clavulanic Acid", Strength: "125 mg"},
		{Name: "Amoxicillin", Strength: "500 mg"},
	})
	want := "Amoxicillin (500mg) + Clavulanic Acid (125mg)"
	if got != want {
		t.Fatalf("FormatCompositionRaw = %q, want %q", got, want)
	}
}

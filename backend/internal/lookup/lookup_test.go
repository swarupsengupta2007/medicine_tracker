package lookup

import (
	"context"
	"testing"

	"github.com/swarup/medicine_tracker/backend/internal/config"
	"github.com/swarup/medicine_tracker/backend/internal/db"
)

func TestParseCompositionRaw(t *testing.T) {
	ings := ParseCompositionRaw("Amoxycillin (500 mg) + Clavulanic Acid (125mg)")
	if len(ings) != 2 {
		t.Fatalf("expected 2 ingredients, got %d", len(ings))
	}
	if ings[0].Name != "Amoxycillin" || ings[0].Strength != "500mg" {
		t.Fatalf("unexpected first ingredient: %+v", ings[0])
	}
	if ings[1].Name != "Clavulanic Acid" || ings[1].Strength != "125mg" {
		t.Fatalf("unexpected second ingredient: %+v", ings[1])
	}

	tail := ParseCompositionRaw("Paracetamol 650 mg")
	if len(tail) != 1 || tail[0].Name != "Paracetamol" || tail[0].Strength != "650mg" {
		t.Fatalf("unexpected tail strength parse: %+v", tail)
	}
}

func TestFTSCatalogLookup(t *testing.T) {
	conn, err := db.Open(":memory:")
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	defer conn.Close()

	_, err = conn.Exec(`
		INSERT INTO catalog_drugs (brand_name, composition_raw, dosage_form, suggested_category)
		VALUES ('Dolo 650 Tablet', 'Paracetamol (650mg)', 'Tablet', 'Pain & Fever'),
		       ('Pan-D Capsule PR', 'Domperidone (30mg) + Pantoprazole (40mg)', 'Capsule', 'Stomach & Digestion')
	`)
	if err != nil {
		t.Fatalf("seed catalog_drugs: %v", err)
	}

	svc := NewService(conn, config.Load())
	res, err := svc.Search(context.Background(), "dolo", "")
	if err != nil {
		t.Fatalf("Search error: %v", err)
	}
	if len(res.Suggestions) != 1 {
		t.Fatalf("expected 1 suggestion, got %d", len(res.Suggestions))
	}
	if res.Suggestions[0].CanonicalKey != "paracetamol:650mg" {
		t.Fatalf("unexpected canonical key: %q", res.Suggestions[0].CanonicalKey)
	}

	// Verify household product + ingredient loading does not deadlock with MaxOpenConns(1).
	_, err = conn.Exec(`
		INSERT INTO composition_groups (id, category_id, canonical_key, display_name, created_at, updated_at)
		VALUES (1, 1, 'paracetamol:650mg', 'Paracetamol 650mg', '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z');
		INSERT INTO composition_ingredients (composition_group_id, ingredient_name, ingredient_norm, strength, sort_order)
		VALUES (1, 'Paracetamol', 'paracetamol', '650mg', 0);
		INSERT INTO products (composition_group_id, brand_name, brand_norm, default_unit, created_at, updated_at)
		VALUES (1, 'Calpol 650', 'calpol 650', 'tablets', '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z');
	`)
	if err != nil {
		t.Fatalf("seed household product: %v", err)
	}
	hhRes, err := svc.Search(context.Background(), "calpol", "")
	if err != nil {
		t.Fatalf("household Search error: %v", err)
	}
	if len(hhRes.Suggestions) != 1 || hhRes.Suggestions[0].Source != "household" || len(hhRes.Suggestions[0].Ingredients) != 1 {
		t.Fatalf("unexpected household lookup result: %+v", hhRes.Suggestions)
	}
}

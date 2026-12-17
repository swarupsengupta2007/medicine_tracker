package model

// Role represents the RBAC role assigned to a household user.
type Role string

const (
	RoleAdmin  Role = "admin"
	RoleMember Role = "member"
	RoleViewer Role = "viewer"
)

// BatchStatus tracks the lifecycle state of a medicine batch.
type BatchStatus string

const (
	BatchActive   BatchStatus = "active"
	BatchArchived BatchStatus = "archived"
	BatchDisposed BatchStatus = "disposed"
)

type User struct {
	ID          int64  `json:"id"`
	Username    string `json:"username"`
	DisplayName string `json:"display_name"`
	Role        Role   `json:"role"`
	IsActive    bool   `json:"is_active"`
	CreatedAt   string `json:"created_at"`
}

type Category struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	Slug      string `json:"slug"`
	Icon      string `json:"icon"`
	Color     string `json:"color"`
	SortOrder int    `json:"sort_order"`
}

type Location struct {
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
}

type IngredientInput struct {
	Name     string `json:"name"`
	Strength string `json:"strength"`
}

type CompositionGroup struct {
	ID                int64             `json:"id"`
	CategoryID        int64             `json:"category_id"`
	CategoryName      string            `json:"category_name,omitempty"`
	CanonicalKey      string            `json:"canonical_key"`
	DisplayName       string            `json:"display_name"`
	DosageForm        string            `json:"dosage_form"`
	LowStockThreshold *float64          `json:"low_stock_threshold,omitempty"`
	LowStockUnit      string            `json:"low_stock_unit,omitempty"`
	Notes             string            `json:"notes,omitempty"`
	TotalQuantity     float64           `json:"total_quantity"`
	IsLowStock        bool              `json:"is_low_stock"`
	Ingredients       []IngredientInput `json:"ingredients,omitempty"`
	Batches           []BatchView       `json:"batches,omitempty"`
}

type BatchView struct {
	ID              int64       `json:"id"`
	ProductID       int64       `json:"product_id"`
	BrandName       string      `json:"brand_name"`
	DosageForm      string      `json:"dosage_form"`
	Barcode         string      `json:"barcode,omitempty"`
	LocationID      int64       `json:"location_id"`
	LocationName    string      `json:"location_name"`
	SubNote         string      `json:"sub_note,omitempty"`
	BatchNumber     string      `json:"batch_number,omitempty"`
	ExpiryYM        string      `json:"expiry_ym"`
	ExpiryDisplay   string      `json:"expiry_display"`
	ExpiryState     string      `json:"expiry_state"` // expired | critical | soon | ok
	Quantity        float64     `json:"quantity"`
	InitialQuantity float64     `json:"initial_quantity"`
	Unit            string      `json:"unit"`
	Status          BatchStatus `json:"status"`
	IsEarliestFEFO  bool        `json:"is_earliest_fefo"`
	CreatedAt       string      `json:"created_at"`
}

type CategoryGroup struct {
	Category Category           `json:"category"`
	Groups   []CompositionGroup `json:"groups"`
}

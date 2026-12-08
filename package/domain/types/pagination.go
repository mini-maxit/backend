package types

// PaginationParams lives here, not in schemas, so repositories can take it without depending on the API contract.
type PaginationParams struct {
	Limit  int    `json:"limit" validate:"gte=1,lte=100"`
	Offset int    `json:"offset" validate:"gte=0"`
	Sort   string `json:"sort" validate:"omitempty,sort"`
}

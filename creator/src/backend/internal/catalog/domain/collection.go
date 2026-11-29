package domain

type ProductRef struct {
	Platform string
	ItemID   string
}

// ProductDetail retains the persisted collection-cache fields.
type ProductDetail struct {
	Title              string
	Cover              string
	Detail             string
	UpstreamItemID     string `json:"upstreamItemId,omitempty"`
	MatchedUpstreamSKU string `json:"matchedUpstreamSku,omitempty"`
}

type CollectedProduct struct {
	ID        string
	CreatedAt string
	ProductDetail
}

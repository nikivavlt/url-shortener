package domain

import "time"

// CreateInput holds the parameters for creating a short link.
type CreateInput struct {
	OriginalURL string
	UserID      string
	ExpiresIn   *int64 // nil = never expires
}

// CreateOutput describes a newly created short link.
type CreateOutput struct {
	ShortCode string
	ShortURL  string
}

// RedirectInput holds the short code being resolved and metadata about the visitor.
type RedirectInput struct {
	ShortCode string
	IP        string
	UserAgent string
	Referer   string
}

// ListOutput is a page of a user's links. NextCursor is empty on the last page.
type ListOutput struct {
	Links      []*Link
	NextCursor string
}

// BrokerMessage is the click event published to Kafka on each redirect.
type BrokerMessage struct {
	ShortCode string    `json:"short_code"`
	UserID    string    `json:"user_id"`
	ClickedAt time.Time `json:"clicked_at"`
	IP        string    `json:"ip"`
	UserAgent string    `json:"user_agent"`
	Referer   string    `json:"referer"`
}

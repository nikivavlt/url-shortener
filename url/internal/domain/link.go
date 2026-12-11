package domain

import "time"

// Link is a short code mapped to its original URL.
type Link struct {
	ID          string
	ShortCode   string
	OriginalURL string
	UserID      string
	CreatedAt   time.Time
	UpdatedAt   time.Time
	ExpiresAt   *time.Time // nil = never expires
	IsActive    bool
}

// Available reports whether the link is active and not expired at now.
func (l *Link) Available(now time.Time) bool {
	return l.IsActive && (l.ExpiresAt == nil || l.ExpiresAt.After(now))
}

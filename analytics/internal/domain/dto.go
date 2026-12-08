package domain

import (
	"errors"
	"time"
)

// Errors returned by the analytics service.
var (
	ErrNotFound         = errors.New("url not found")
	ErrPermissionDenied = errors.New("permission denied")
)

// ClickEvent is a single redirect of a short link.
type ClickEvent struct {
	EventID   string    `json:"-"`
	ShortCode string    `json:"short_code"`
	UserID    string    `json:"user_id"`
	ClickedAt time.Time `json:"clicked_at"`
	IP        string    `json:"ip"`
	UserAgent string    `json:"user_agent"`
	Referer   string    `json:"referer"`
}

// DayCount is the number of clicks on a single day.
type DayCount struct {
	Date  time.Time
	Count int64
}

// RefererCount is the number of clicks from a single referer.
type RefererCount struct {
	Referer string
	Count   int64
}

// Analytics summarizes the clicks on a short link.
type Analytics struct {
	TotalClicks int64
	ByDay       []DayCount
	TopReferers []RefererCount
}

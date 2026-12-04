package service

import (
	"context"
	"fmt"

	"github.com/nikivavlt/url-shortener/analytics/internal/domain"
	urlv1 "github.com/nikivavlt/url-shortener/shared/pkg/proto/url/v1"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

const (
	defaultDays = 30
	maxDays     = 365
)

// Repository queries click analytics.
type Repository interface {
	GetAnalytics(ctx context.Context, shortCode string, days int) (*domain.Analytics, error)
}

// URLClient retrieves links from the URL service.
type URLClient interface {
	GetURL(ctx context.Context, request *urlv1.GetURLRequest) (*urlv1.GetURLResponse, error)
}

// AnalyticsService returns click analytics to the owners of short links.
type AnalyticsService struct {
	repo   Repository
	client URLClient
}

// New creates an AnalyticsService.
func New(repo Repository, urlClient URLClient) *AnalyticsService {
	return &AnalyticsService{repo: repo, client: urlClient}
}

// GetAnalytics returns click analytics for a short link owned by userID. days is clamped to 1-365 and defaults to 30.
func (s *AnalyticsService) GetAnalytics(ctx context.Context, userID, shortCode string, days int) (*domain.Analytics, error) {
	if days <= 0 {
		days = defaultDays
	}
	if days > maxDays {
		days = maxDays
	}

	res, err := s.client.GetURL(ctx, &urlv1.GetURLRequest{ShortCode: shortCode})
	if err != nil {
		if status.Code(err) == codes.NotFound {
			return nil, domain.ErrNotFound
		}

		return nil, fmt.Errorf("get url: %w", err)
	}

	if res.GetUserId() != userID {
		return nil, domain.ErrPermissionDenied
	}

	return s.repo.GetAnalytics(ctx, shortCode, days)
}

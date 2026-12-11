package handler

import (
	"context"
	"errors"
	"log/slog"

	"github.com/nikivavlt/url-shortener/analytics/internal/domain"
	"github.com/nikivavlt/url-shortener/analytics/internal/service"
	analytics_v1 "github.com/nikivavlt/url-shortener/shared/pkg/proto/analytics/v1"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// AnalyticsHandler implements the analytics gRPC service.
type AnalyticsHandler struct {
	analytics_v1.UnimplementedAnalyticsServiceServer
	svc *service.AnalyticsService
}

// New creates an AnalyticsHandler backed by the given service.
func New(svc *service.AnalyticsService) *AnalyticsHandler {
	return &AnalyticsHandler{svc: svc}
}

// GetAnalytics retrieves click analytics for a short link owned by the requesting user.
func (h *AnalyticsHandler) GetAnalytics(ctx context.Context, req *analytics_v1.GetAnalyticsRequest) (*analytics_v1.GetAnalyticsResponse, error) {
	if req.GetShortCode() == "" || req.GetUserId() == "" {
		return nil, status.Error(codes.InvalidArgument, "short_code and user_id are required")
	}

	analytics, err := h.svc.GetAnalytics(ctx, req.GetUserId(), req.GetShortCode(), int(req.GetDays()))
	if err != nil {
		return nil, toGRPCError(ctx, err)
	}

	resp := &analytics_v1.GetAnalyticsResponse{ShortCode: req.GetShortCode(), TotalClicks: analytics.TotalClicks}
	for _, d := range analytics.ByDay {
		resp.ClicksByDay = append(resp.ClicksByDay, &analytics_v1.DayClicks{
			Date: d.Date.Format("2006-01-02"), Clicks: d.Count,
		})
	}
	for _, r := range analytics.TopReferers {
		resp.TopReferers = append(resp.TopReferers, &analytics_v1.RefererClicks{
			Referer: r.Referer, Clicks: r.Count,
		})
	}
	return resp, nil
}

func toGRPCError(ctx context.Context, err error) error {
	switch {
	case errors.Is(err, domain.ErrNotFound):
		return status.Error(codes.NotFound, "url not found")
	case errors.Is(err, domain.ErrPermissionDenied):
		return status.Error(codes.PermissionDenied, "you don't own this url")
	default:
		slog.ErrorContext(ctx, "internal error", "err", err)
		return status.Error(codes.Internal, "internal error")
	}
}

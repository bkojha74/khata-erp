package grpcadapter

import (
	"context"

	"github.com/khata-erp/backend/pkg/auth"
	khatabookv1 "github.com/khata-erp/backend/pkg/gen/khatabook/v1"
	"github.com/khata-erp/backend/services/khatabook-service/internal/application"
	"github.com/khata-erp/backend/services/khatabook-service/internal/domain"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type Server struct {
	khatabookv1.UnimplementedKhatabookInternalServiceServer
	svc *application.Service
}

func NewServer(svc *application.Service, internalSecret []byte) *grpc.Server {
	gs := grpc.NewServer(grpc.UnaryInterceptor(auth.UnaryServerAuthInterceptor(internalSecret)))
	khatabookv1.RegisterKhatabookInternalServiceServer(gs, &Server{svc: svc})
	return gs
}

func (s *Server) PostEntry(ctx context.Context, req *khatabookv1.PostEntryRequest) (*khatabookv1.KhataEntryResponse, error) {
	entry, err := s.svc.PostEntry(ctx, application.PostEntryInput{
		CustomerID:         req.CustomerId,
		TxnID:              req.TxnId,
		Direction:          domain.Direction(req.Direction),
		AmountPaise:        req.AmountPaise,
		SourceType:         domain.SourceType(req.SourceType),
		PaymentMode:        req.PaymentMode,
		LinkedInvoiceID:    req.LinkedInvoiceId,
		Notes:              req.Notes,
		EnforceCreditLimit: req.EnforceCreditLimit,
	})
	if err != nil {
		return nil, status.Error(codes.FailedPrecondition, err.Error())
	}
	return toProtoEntry(entry), nil
}

func (s *Server) ReverseByTxn(ctx context.Context, req *khatabookv1.ReverseByTxnRequest) (*khatabookv1.KhataEntryResponse, error) {
	rev, err := s.svc.ReverseByTxn(ctx, req.OriginalTxnId, req.ReversalTxnId, req.Reason)
	if err != nil {
		return nil, status.Error(codes.NotFound, err.Error())
	}
	return toProtoEntry(rev), nil
}

func toProtoEntry(e domain.KhataEntry) *khatabookv1.KhataEntryResponse {
	return &khatabookv1.KhataEntryResponse{
		EntryId:             e.EntryID,
		TenantId:            e.TenantID,
		CustomerId:          e.CustomerID,
		TxnId:               e.TxnID,
		DocNumber:           e.DocNumber,
		Direction:           string(e.Direction),
		AmountPaise:         e.AmountPaise,
		RunningBalancePaise: e.RunningBalancePaise,
		SourceType:          string(e.SourceType),
	}
}

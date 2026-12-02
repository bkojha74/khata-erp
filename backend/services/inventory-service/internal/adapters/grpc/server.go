package grpcadapter

import (
	"context"

	"github.com/khata-erp/backend/pkg/auth"
	inventoryv1 "github.com/khata-erp/backend/pkg/gen/inventory/v1"
	"github.com/khata-erp/backend/services/inventory-service/internal/application"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type Server struct {
	inventoryv1.UnimplementedInventoryInternalServiceServer
	svc *application.Service
}

func NewServer(svc *application.Service, internalSecret []byte) *grpc.Server {
	gs := grpc.NewServer(grpc.UnaryInterceptor(auth.UnaryServerAuthInterceptor(internalSecret)))
	inventoryv1.RegisterInventoryInternalServiceServer(gs, &Server{svc: svc})
	return gs
}

func (s *Server) ReserveStock(ctx context.Context, req *inventoryv1.ReserveStockRequest) (*inventoryv1.ReserveStockResponse, error) {
	lines := make([]application.ReserveLineInput, 0, len(req.Lines))
	for _, l := range req.Lines {
		lines = append(lines, application.ReserveLineInput{ItemID: l.ItemId, QtyMilli: l.QtyMilli})
	}
	res, err := s.svc.ReserveStock(ctx, application.ReserveStockInput{
		TxnID:               req.TxnId,
		NegativeStockPolicy: req.NegativeStockPolicy,
		Lines:               lines,
	})
	if err != nil {
		return nil, status.Error(codes.FailedPrecondition, err.Error())
	}
	outLines := make([]*inventoryv1.ReservedLineSnapshot, 0, len(res.Lines))
	for _, rl := range res.Lines {
		outLines = append(outLines, &inventoryv1.ReservedLineSnapshot{
			ItemId:       rl.ItemID,
			Sku:          rl.SKU,
			Name:         rl.Name,
			HsnCode:      rl.HSNCode,
			TaxCategory:  rl.TaxCategory,
			GstRateBps:   rl.GSTRateBps,
			CessBps:      rl.CessBps,
			TaxInclusive: rl.TaxInclusive,
			QtyMilli:     rl.QtyMilli,
			UnitWacPaise: rl.UnitWACPaise,
		})
	}
	return &inventoryv1.ReserveStockResponse{
		ReservationId: res.ReservationID,
		TenantId:      res.TenantID,
		BranchId:      res.BranchID,
		TxnId:         res.TxnID,
		Status:        string(res.Status),
		Lines:         outLines,
	}, nil
}

func (s *Server) ConfirmReservation(ctx context.Context, req *inventoryv1.ReservationTxnRequest) (*inventoryv1.ReservationResponse, error) {
	res, err := s.svc.ConfirmReservation(ctx, req.TxnId)
	if err != nil {
		return nil, status.Error(codes.FailedPrecondition, err.Error())
	}
	return &inventoryv1.ReservationResponse{
		ReservationId: res.ReservationID,
		TxnId:         res.TxnID,
		Status:        string(res.Status),
	}, nil
}

func (s *Server) ReleaseReservation(ctx context.Context, req *inventoryv1.ReservationTxnRequest) (*inventoryv1.ReservationResponse, error) {
	res, err := s.svc.ReleaseReservation(ctx, req.TxnId)
	if err != nil {
		return nil, status.Error(codes.FailedPrecondition, err.Error())
	}
	return &inventoryv1.ReservationResponse{
		ReservationId: res.ReservationID,
		TxnId:         res.TxnID,
		Status:        string(res.Status),
	}, nil
}

func (s *Server) RestoreReturnStock(ctx context.Context, req *inventoryv1.RestoreReturnStockRequest) (*inventoryv1.RestoreReturnStockResponse, error) {
	lines := make([]application.ReturnRestoreLine, 0, len(req.Lines))
	for _, l := range req.Lines {
		lines = append(lines, application.ReturnRestoreLine{
			ItemID:       l.ItemId,
			QtyMilli:     l.QtyMilli,
			UnitWACPaise: l.UnitWacPaise,
		})
	}
	if err := s.svc.RestoreReturnStock(ctx, req.TxnId, lines); err != nil {
		return nil, status.Error(codes.FailedPrecondition, err.Error())
	}
	return &inventoryv1.RestoreReturnStockResponse{Restored: true}, nil
}

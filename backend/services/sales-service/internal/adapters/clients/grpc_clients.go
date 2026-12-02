package clients

import (
	"context"
	"time"

	"github.com/khata-erp/backend/pkg/auth"
	inventoryv1 "github.com/khata-erp/backend/pkg/gen/inventory/v1"
	khatabookv1 "github.com/khata-erp/backend/pkg/gen/khatabook/v1"
	"github.com/khata-erp/backend/pkg/tenant"
	"github.com/khata-erp/backend/services/sales-service/internal/application"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
)

type GRPCInventoryClient struct {
	client         inventoryv1.InventoryInternalServiceClient
	internalSecret []byte
}

func NewGRPCInventoryClient(target string, internalSecret []byte) (*GRPCInventoryClient, *grpc.ClientConn, error) {
	conn, err := grpc.NewClient(target, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		return nil, nil, err
	}
	return &GRPCInventoryClient{
		client:         inventoryv1.NewInventoryInternalServiceClient(conn),
		internalSecret: internalSecret,
	}, conn, nil
}

func (c *GRPCInventoryClient) withAuthCtx(ctx context.Context) (context.Context, context.CancelFunc) {
	if sc, err := tenant.FromContext(ctx); err == nil {
		ctx = auth.InjectSignedGRPCMetadata(ctx, sc, c.internalSecret)
	}
	return context.WithTimeout(ctx, 5*time.Second)
}

func (c *GRPCInventoryClient) ReserveStock(ctx context.Context, txnID, policy string, lines []application.ReserveLineReq) ([]application.ReservedLine, error) {
	gCtx, cancel := c.withAuthCtx(ctx)
	defer cancel()
	reqLines := make([]*inventoryv1.ReserveLine, 0, len(lines))
	for _, l := range lines {
		reqLines = append(reqLines, &inventoryv1.ReserveLine{ItemId: l.ItemID, QtyMilli: l.QtyMilli})
	}
	resp, err := c.client.ReserveStock(gCtx, &inventoryv1.ReserveStockRequest{
		TxnId:               txnID,
		NegativeStockPolicy: policy,
		Lines:               reqLines,
	})
	if err != nil {
		return nil, err
	}
	out := make([]application.ReservedLine, 0, len(resp.Lines))
	for _, rl := range resp.Lines {
		out = append(out, application.ReservedLine{
			ItemID:       rl.ItemId,
			SKU:          rl.Sku,
			Name:         rl.Name,
			HSNCode:      rl.HsnCode,
			TaxCategory:  rl.TaxCategory,
			GSTRateBps:   rl.GstRateBps,
			CessBps:      rl.CessBps,
			TaxInclusive: rl.TaxInclusive,
			QtyMilli:     rl.QtyMilli,
			UnitWACPaise: rl.UnitWacPaise,
		})
	}
	return out, nil
}

func (c *GRPCInventoryClient) ConfirmReservation(ctx context.Context, txnID string) error {
	gCtx, cancel := c.withAuthCtx(ctx)
	defer cancel()
	_, err := c.client.ConfirmReservation(gCtx, &inventoryv1.ReservationTxnRequest{TxnId: txnID})
	return err
}

func (c *GRPCInventoryClient) ReleaseReservation(ctx context.Context, txnID string) error {
	gCtx, cancel := c.withAuthCtx(ctx)
	defer cancel()
	_, err := c.client.ReleaseReservation(gCtx, &inventoryv1.ReservationTxnRequest{TxnId: txnID})
	return err
}

func (c *GRPCInventoryClient) RestoreReturnStock(ctx context.Context, txnID string, lines []application.ReturnStockReq) error {
	gCtx, cancel := c.withAuthCtx(ctx)
	defer cancel()
	reqLines := make([]*inventoryv1.ReturnStockLine, 0, len(lines))
	for _, l := range lines {
		reqLines = append(reqLines, &inventoryv1.ReturnStockLine{
			ItemId:       l.ItemID,
			QtyMilli:     l.QtyMilli,
			UnitWacPaise: l.UnitWACPaise,
		})
	}
	_, err := c.client.RestoreReturnStock(gCtx, &inventoryv1.RestoreReturnStockRequest{
		TxnId: txnID,
		Lines: reqLines,
	})
	return err
}

type GRPCKhatabookClient struct {
	client         khatabookv1.KhatabookInternalServiceClient
	internalSecret []byte
}

func NewGRPCKhatabookClient(target string, internalSecret []byte) (*GRPCKhatabookClient, *grpc.ClientConn, error) {
	conn, err := grpc.NewClient(target, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		return nil, nil, err
	}
	return &GRPCKhatabookClient{
		client:         khatabookv1.NewKhatabookInternalServiceClient(conn),
		internalSecret: internalSecret,
	}, conn, nil
}

func (c *GRPCKhatabookClient) withAuthCtx(ctx context.Context) (context.Context, context.CancelFunc) {
	if sc, err := tenant.FromContext(ctx); err == nil {
		ctx = auth.InjectSignedGRPCMetadata(ctx, sc, c.internalSecret)
	}
	return context.WithTimeout(ctx, 5*time.Second)
}

func (c *GRPCKhatabookClient) PostSaleCredit(ctx context.Context, customerID, txnID, invoiceID string, amountPaise int64, enforceLimit bool) error {
	gCtx, cancel := c.withAuthCtx(ctx)
	defer cancel()
	_, err := c.client.PostEntry(gCtx, &khatabookv1.PostEntryRequest{
		CustomerId:         customerID,
		TxnId:              txnID,
		Direction:          "DEBIT",
		AmountPaise:        amountPaise,
		SourceType:         "CREDIT_SALE",
		LinkedInvoiceId:    invoiceID,
		EnforceCreditLimit: enforceLimit,
	})
	return err
}

func (c *GRPCKhatabookClient) ReverseByTxn(ctx context.Context, origTxnID, reversalTxnID, reason string) error {
	gCtx, cancel := c.withAuthCtx(ctx)
	defer cancel()
	_, err := c.client.ReverseByTxn(gCtx, &khatabookv1.ReverseByTxnRequest{
		OriginalTxnId: origTxnID,
		ReversalTxnId: reversalTxnID,
		Reason:        reason,
	})
	return err
}

func (c *GRPCKhatabookClient) PostReturnCredit(ctx context.Context, customerID, txnID, invoiceID string, amountPaise int64, reason string) error {
	gCtx, cancel := c.withAuthCtx(ctx)
	defer cancel()
	_, err := c.client.PostEntry(gCtx, &khatabookv1.PostEntryRequest{
		CustomerId:      customerID,
		TxnId:           txnID,
		Direction:       "CREDIT",
		AmountPaise:     amountPaise,
		SourceType:      "RETURN_CREDIT",
		LinkedInvoiceId: invoiceID,
		Notes:           reason,
	})
	return err
}

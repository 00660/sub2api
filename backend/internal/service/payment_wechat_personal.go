package service

import (
	"context"
	"crypto/rand"
	"fmt"
	"math"
	"math/big"
	"strconv"
	"strings"
	"time"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/ent/paymentorder"
	"github.com/Wei-Shaw/sub2api/internal/payment"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

const (
	wechatPersonalTailCentMinOffset = -10
	wechatPersonalTailCentMaxOffset = 9
)

func (s *PaymentService) adjustWechatPersonalPayAmount(ctx context.Context, payAmountStr string, payAmount float64, sel *payment.InstanceSelection) (string, float64, error) {
	if sel == nil || strings.TrimSpace(sel.ProviderKey) != payment.TypeWechatPersonal {
		return payAmountStr, payAmount, nil
	}

	currency := paymentProviderConfigCurrency(sel.ProviderKey, sel.Config)
	baseMinor, err := payment.AmountToMinorUnit(payAmountStr, currency)
	if err != nil {
		return "", 0, infraerrors.BadRequest("INVALID_AMOUNT", err.Error()).WithMetadata(map[string]string{"currency": currency})
	}

	occupied, err := s.wechatPersonalOccupiedAmounts(ctx, strings.TrimSpace(sel.InstanceID), currency)
	if err != nil {
		return "", 0, err
	}

	for _, candidateMinor := range wechatPersonalTailCentCandidates(baseMinor) {
		if _, exists := occupied[candidateMinor]; exists {
			continue
		}
		amount := payment.MinorUnitToAmount(candidateMinor, currency)
		return payment.FormatAmountForCurrency(amount, currency), amount, nil
	}

	return "", 0, infraerrors.TooManyRequests("WECHAT_PERSONAL_AMOUNT_EXHAUSTED", "no available personal WeChat QR amount slot").
		WithMetadata(map[string]string{"base_amount": payAmountStr, "instance_id": sel.InstanceID})
}

func wechatPersonalTailCentCandidates(baseMinor int64) []int64 {
	window := wechatPersonalTailCentWindow(baseMinor)
	if len(window) <= 1 {
		return window
	}
	start := randomWechatPersonalTailCentStart(len(window))
	if start <= 0 {
		return window
	}
	out := make([]int64, 0, len(window))
	out = append(out, window[start:]...)
	out = append(out, window[:start]...)
	return out
}

func wechatPersonalTailCentWindow(baseMinor int64) []int64 {
	out := make([]int64, 0, wechatPersonalTailCentMaxOffset-wechatPersonalTailCentMinOffset+1)
	for offset := int64(wechatPersonalTailCentMinOffset); offset <= int64(wechatPersonalTailCentMaxOffset); offset++ {
		candidate := baseMinor + offset
		if candidate <= 0 {
			continue
		}
		out = append(out, candidate)
	}
	return out
}

func randomWechatPersonalTailCentStart(size int) int {
	if size <= 1 {
		return 0
	}
	n, err := rand.Int(rand.Reader, big.NewInt(int64(size)))
	if err != nil {
		return int(time.Now().UnixNano() % int64(size))
	}
	return int(n.Int64())
}

func (s *PaymentService) wechatPersonalOccupiedAmounts(ctx context.Context, instanceID string, currency string) (map[int64]struct{}, error) {
	now := time.Now()
	grace := now.Add(-paymentGraceMinutes * time.Minute)
	q := s.entClient.PaymentOrder.Query().Where(
		paymentorder.ProviderKeyEQ(payment.TypeWechatPersonal),
		paymentorder.Or(
			paymentorder.StatusEQ(OrderStatusPending),
			paymentorder.And(
				paymentorder.StatusEQ(OrderStatusExpired),
				paymentorder.UpdatedAtGTE(grace),
			),
		),
	)
	if instanceID != "" {
		q = q.Where(paymentorder.ProviderInstanceIDEQ(instanceID))
	}
	orders, err := q.All(ctx)
	if err != nil {
		return nil, fmt.Errorf("query personal wechat pending amounts: %w", err)
	}

	occupied := make(map[int64]struct{}, len(orders))
	for _, order := range orders {
		minor, err := payment.AmountToMinorUnit(payment.FormatAmountForCurrency(order.PayAmount, currency), currency)
		if err != nil {
			continue
		}
		occupied[minor] = struct{}{}
	}
	return occupied, nil
}

func (s *PaymentService) handleWechatPersonalNotification(ctx context.Context, n *payment.PaymentNotification, pk string) error {
	currency := payment.DefaultPaymentCurrency
	paidMinor, err := payment.AmountToMinorUnit(payment.FormatAmountForCurrency(n.Amount, currency), currency)
	if err != nil {
		return fmt.Errorf("invalid personal wechat notification amount: %w", err)
	}

	instanceID := strings.TrimSpace(n.Metadata["provider_instance_id"])
	tolerance := paymentAmountToleranceForCurrency(currency)
	grace := time.Now().Add(-paymentGraceMinutes * time.Minute)
	q := s.entClient.PaymentOrder.Query().Where(
		paymentorder.ProviderKeyEQ(payment.TypeWechatPersonal),
		paymentorder.PayAmountGTE(math.Max(0, n.Amount-tolerance)),
		paymentorder.PayAmountLTE(n.Amount+tolerance),
		paymentorder.Or(
			paymentorder.StatusEQ(OrderStatusPending),
			paymentorder.And(
				paymentorder.StatusEQ(OrderStatusExpired),
				paymentorder.UpdatedAtGTE(grace),
			),
		),
	)
	if instanceID != "" {
		q = q.Where(paymentorder.ProviderInstanceIDEQ(instanceID))
	}

	orders, err := q.Order(dbent.Asc(paymentorder.FieldCreatedAt)).All(ctx)
	if err != nil {
		return fmt.Errorf("query personal wechat matching orders: %w", err)
	}

	matches := make([]*dbent.PaymentOrder, 0, len(orders))
	for _, order := range orders {
		orderMinor, err := payment.AmountToMinorUnit(payment.FormatAmountForCurrency(order.PayAmount, currency), currency)
		if err != nil {
			continue
		}
		if orderMinor == paidMinor {
			matches = append(matches, order)
		}
	}

	switch len(matches) {
	case 0:
		return fmt.Errorf("%w: wechat_personal amount=%s instance_id=%s", ErrOrderNotFound, strconv.FormatFloat(n.Amount, 'f', 2, 64), instanceID)
	case 1:
		return s.confirmPayment(ctx, matches[0].ID, n.TradeNo, n.Amount, pk, n.Metadata)
	default:
		return fmt.Errorf("ambiguous personal wechat payment: amount=%s instance_id=%s matches=%d", strconv.FormatFloat(n.Amount, 'f', 2, 64), instanceID, len(matches))
	}
}

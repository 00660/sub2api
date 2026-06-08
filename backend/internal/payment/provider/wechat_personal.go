package provider

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/payment"
)

const wechatPersonalCurrency = payment.DefaultPaymentCurrency

var wechatPersonalAmountPattern = regexp.MustCompile(`(?:￥|¥)?\s*([0-9]+(?:\.[0-9]{1,2})?)\s*(?:元|RMB|CNY)?`)

// WechatPersonal returns a static personal collection QR code and verifies
// payment notifications pushed by the phone-side listener.
type WechatPersonal struct {
	instanceID string
	config     map[string]string
}

func NewWechatPersonal(instanceID string, config map[string]string) (*WechatPersonal, error) {
	cfg := cloneStringMap(config)
	if resolveConfigValue(cfg, "qrCode", "qr_code", "qrUrl", "qr_url") == "" {
		return nil, fmt.Errorf("wechat personal config missing required key: qrCode")
	}
	return &WechatPersonal{instanceID: instanceID, config: cfg}, nil
}

func (w *WechatPersonal) Name() string        { return "WeChat Personal QR" }
func (w *WechatPersonal) ProviderKey() string { return payment.TypeWechatPersonal }
func (w *WechatPersonal) SupportedTypes() []payment.PaymentType {
	return []payment.PaymentType{payment.TypeWxpay}
}

func (w *WechatPersonal) MerchantIdentityMetadata() map[string]string {
	if w == nil {
		return nil
	}
	out := map[string]string{"currency": wechatPersonalCurrency}
	if payee := resolveConfigValue(w.config, "payeeName", "payee_name"); payee != "" {
		out["payee_name"] = payee
	}
	if w.instanceID != "" {
		out["provider_instance_id"] = w.instanceID
	}
	return out
}

func (w *WechatPersonal) CreatePayment(ctx context.Context, req payment.CreatePaymentRequest) (*payment.CreatePaymentResponse, error) {
	_ = ctx
	return &payment.CreatePaymentResponse{
		TradeNo:    req.OrderID,
		QRCode:     resolveConfigValue(w.config, "qrCode", "qr_code", "qrUrl", "qr_url"),
		Currency:   wechatPersonalCurrency,
		ResultType: payment.CreatePaymentResultOrderCreated,
	}, nil
}

func (w *WechatPersonal) QueryOrder(ctx context.Context, tradeNo string) (*payment.QueryOrderResponse, error) {
	_ = ctx
	return &payment.QueryOrderResponse{
		TradeNo:  strings.TrimSpace(tradeNo),
		Status:   payment.ProviderStatusPending,
		Metadata: w.MerchantIdentityMetadata(),
	}, nil
}

func (w *WechatPersonal) VerifyNotification(ctx context.Context, rawBody string, headers map[string]string) (*payment.PaymentNotification, error) {
	_ = ctx
	if err := w.verifyCallbackSecret(rawBody, headers); err != nil {
		return nil, err
	}
	payload := parseWechatPersonalPayload(rawBody)
	amount, ok := parseWechatPersonalAmount(payload, rawBody)
	if !ok || amount <= 0 {
		return nil, fmt.Errorf("wechat personal notification missing amount")
	}

	orderID := strings.TrimSpace(firstMapValue(payload, "out_trade_no", "outTradeNo", "order_id", "orderId"))
	tradeNo := strings.TrimSpace(firstMapValue(payload, "trade_no", "tradeNo", "transaction_id", "transactionId", "payment_id", "paymentId"))
	if tradeNo == "" {
		tradeNo = buildWechatPersonalTradeNo(rawBody, amount, w.instanceID)
	}

	metadata := w.MerchantIdentityMetadata()
	if metadata == nil {
		metadata = map[string]string{}
	}
	for _, key := range []string{"payer", "payer_name", "payerName", "nickname", "title", "text"} {
		if val := strings.TrimSpace(payload[key]); val != "" {
			metadata[key] = val
		}
	}
	if inst := strings.TrimSpace(firstMapValue(payload, "provider_instance_id", "providerInstanceId", "instance_id", "instanceId")); inst != "" {
		metadata["provider_instance_id"] = inst
	}
	metadata["source"] = payment.TypeWechatPersonal

	return &payment.PaymentNotification{
		TradeNo:  tradeNo,
		OrderID:  orderID,
		Amount:   amount,
		Status:   payment.NotificationStatusSuccess,
		RawData:  rawBody,
		Metadata: metadata,
	}, nil
}

func (w *WechatPersonal) Refund(ctx context.Context, req payment.RefundRequest) (*payment.RefundResponse, error) {
	_, _ = ctx, req
	return nil, fmt.Errorf("wechat personal refund is not supported")
}

func (w *WechatPersonal) verifyCallbackSecret(rawBody string, headers map[string]string) error {
	expected := resolveConfigValue(w.config, "callbackSecret", "callback_secret")
	if expected == "" {
		return nil
	}
	if auth := strings.TrimSpace(headers["authorization"]); strings.HasPrefix(strings.ToLower(auth), "bearer ") {
		if strings.TrimSpace(auth[7:]) == expected {
			return nil
		}
	}
	for _, key := range []string{"x-payment-secret", "x-vxbot-payment-secret"} {
		if strings.TrimSpace(headers[key]) == expected {
			return nil
		}
	}
	payload := parseWechatPersonalPayload(rawBody)
	if firstMapValue(payload, "secret", "callbackSecret", "callback_secret") == expected {
		return nil
	}
	return fmt.Errorf("wechat personal callback secret mismatch")
}

func parseWechatPersonalPayload(rawBody string) map[string]string {
	out := map[string]string{}
	rawBody = strings.TrimSpace(rawBody)
	if rawBody == "" {
		return out
	}
	var obj map[string]any
	if err := json.Unmarshal([]byte(rawBody), &obj); err == nil {
		flattenWechatPersonalJSON("", obj, out)
		return out
	}
	if values, err := url.ParseQuery(rawBody); err == nil && len(values) > 0 {
		for key, vals := range values {
			out[key] = strings.TrimSpace(strings.Join(vals, " "))
		}
		return out
	}
	out["text"] = rawBody
	return out
}

func flattenWechatPersonalJSON(prefix string, in map[string]any, out map[string]string) {
	for key, val := range in {
		nextKey := key
		if prefix != "" {
			nextKey = prefix + "." + key
		}
		switch typed := val.(type) {
		case string:
			out[key] = strings.TrimSpace(typed)
			out[nextKey] = strings.TrimSpace(typed)
		case float64:
			out[key] = strconv.FormatFloat(typed, 'f', -1, 64)
			out[nextKey] = out[key]
		case map[string]any:
			flattenWechatPersonalJSON(nextKey, typed, out)
		default:
			if typed != nil {
				out[key] = strings.TrimSpace(fmt.Sprint(typed))
				out[nextKey] = out[key]
			}
		}
	}
}

func parseWechatPersonalAmount(payload map[string]string, rawBody string) (float64, bool) {
	for _, key := range []string{"amount", "pay_amount", "payAmount", "money", "total", "fee"} {
		if amount, ok := parsePositiveFloat(payload[key]); ok {
			return amount, true
		}
	}
	text := strings.TrimSpace(firstMapValue(payload, "text", "title", "content", "message", "raw"))
	if text == "" {
		text = rawBody
	}
	if !containsWechatPersonalPaymentKeyword(text) {
		return 0, false
	}
	match := wechatPersonalAmountPattern.FindStringSubmatch(text)
	if len(match) < 2 {
		return 0, false
	}
	return parsePositiveFloat(match[1])
}

func parsePositiveFloat(raw string) (float64, bool) {
	raw = strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(raw, "￥"), "¥"))
	if raw == "" {
		return 0, false
	}
	value, err := strconv.ParseFloat(raw, 64)
	return value, err == nil && value > 0
}

func containsWechatPersonalPaymentKeyword(text string) bool {
	for _, keyword := range []string{"收款", "到账", "付款", "支付", "转账", "入账", "已收"} {
		if strings.Contains(text, keyword) {
			return true
		}
	}
	return false
}

func buildWechatPersonalTradeNo(rawBody string, amount float64, instanceID string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(rawBody) + "|" + strconv.FormatFloat(amount, 'f', 2, 64) + "|" + instanceID))
	return "wechat_personal_" + hex.EncodeToString(sum[:8])
}

func resolveConfigValue(config map[string]string, keys ...string) string {
	for _, key := range keys {
		for cfgKey, val := range config {
			if strings.EqualFold(cfgKey, key) && strings.TrimSpace(val) != "" {
				return strings.TrimSpace(val)
			}
		}
	}
	return ""
}

func firstMapValue(values map[string]string, keys ...string) string {
	for _, key := range keys {
		for valueKey, val := range values {
			if strings.EqualFold(valueKey, key) && strings.TrimSpace(val) != "" {
				return strings.TrimSpace(val)
			}
		}
	}
	return ""
}

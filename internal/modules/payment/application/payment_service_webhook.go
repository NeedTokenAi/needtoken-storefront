package application

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	paymentcontract "github.com/dujiao-next/internal/modules/payment/contract"

	paymentdomain "github.com/dujiao-next/internal/modules/payment/domain"

	"github.com/dujiao-next/internal/constants"
	"github.com/dujiao-next/internal/shared/jsonmap"

	"go.uber.org/zap"
)

const (
	maxWebhookLogBodyBytes     = 64 * 1024
	maxWebhookLogErrorMsgRunes = 500
)

// WebhookCallbackInput Webhook 回调输入。
type WebhookCallbackInput struct {
	ChannelID uint
	Headers   map[string]string
	Body      []byte
	ClientIP  string
	Context   context.Context
}

// HandleSyncCallback 处理同步 form callback（alipay/epay/epusdt/bepusdt/tokenpay/okpay）。
// 通过 Registry 找到 adapter 的 CallbackVerifier 能力解析并验签 form/body，然后调 HandleCallback。
// channel 必须由 caller 加载好传入（handler 负责找到 payment→channel 并验证类型）。
func (s *PaymentService) HandleSyncCallback(
	channel *paymentdomain.PaymentChannel,
	form map[string][]string,
	body []byte,
) (*paymentdomain.Payment, error) {
	if channel == nil {
		return nil, ErrPaymentChannelNotFound
	}
	if s.paymentProviderRegistry == nil {
		return nil, ErrPaymentProviderNotSupported
	}

	p, ok := s.paymentProviderRegistry.Lookup(channel.ProviderType, channel.ChannelType)
	if !ok {
		return nil, ErrPaymentProviderNotSupported
	}
	verifier, ok := p.(paymentcontract.GatewayCallbackVerifier)
	if !ok {
		return nil, ErrPaymentProviderNotSupported
	}

	result, err := verifier.VerifyCallback(channel.ConfigJSON, form, body)
	if err != nil {
		return nil, mapProviderErrorToService(err)
	}

	// WebhookResult = CallbackResult（类型别名），findWebhookPayment 直接复用。
	payment, err := s.findWebhookPayment(channel.ID, result)
	if err != nil {
		return nil, err
	}

	payload := jsonmap.JSON{}
	if result.Payload != nil {
		payload = result.Payload
	}

	callbackInput := PaymentCallbackInput{
		PaymentID:   payment.ID,
		OrderNo:     result.OrderNo,
		ChannelID:   channel.ID,
		Status:      result.Status,
		ProviderRef: pickFirstNonEmpty(result.ProviderRef, payment.ProviderRef),
		Amount:      result.Amount,
		Currency:    strings.ToUpper(strings.TrimSpace(result.Currency)),
		PaidAt:      result.PaidAt,
		Payload:     payload,
	}
	return s.HandleCallback(callbackInput)
}

// HandlePaypalWebhook 处理 PayPal webhook。
func (s *PaymentService) HandlePaypalWebhook(input WebhookCallbackInput) (*paymentdomain.Payment, string, error) {
	return s.handleWebhookViaRegistry(
		input,
		constants.PaymentProviderOfficial,
		constants.PaymentChannelTypePaypal,
	)
}

// HandleDujiaoPayWebhook 处理 DujiaoPay webhook。
//
// DujiaoPay 的 channel_type 是 token_id（tron-usdt/base-usdc 等），同一个 webhook
// 入口不能预先知道 token_id。channel_id 缺失时按 provider_type 拉取所有启用渠道，
// 用 webhook_secret 逐个验签；只有签名匹配的渠道才会进入落库流程。
func (s *PaymentService) HandleDujiaoPayWebhook(input WebhookCallbackInput) (*paymentdomain.Payment, string, error) {
	log := paymentLogger(
		"provider", constants.PaymentProviderDujiaoPay,
		"channel_id", input.ChannelID,
		"body_size", len(input.Body),
	)

	if input.ChannelID == 0 {
		candidates, _, err := s.channelRepo.List(paymentcontract.ChannelListFilter{
			ProviderType: constants.PaymentProviderDujiaoPay,
			ActiveOnly:   true,
		})
		if err != nil {
			log.Errorw("payment_webhook_candidates_list_failed", "error", err)
			return nil, "", ErrPaymentUpdateFailed
		}
		if len(candidates) == 0 {
			log.Warnw("payment_webhook_no_candidate_channel")
			return nil, "", ErrPaymentChannelNotFound
		}

		var lastErr error
		for i := range candidates {
			channel := candidates[i]
			result, err := s.tryParseWebhookWithChannel(&channel, input)
			if err != nil {
				log.Debugw("payment_webhook_candidate_parse_failed",
					"candidate_channel_id", channel.ID,
					"channel_type", channel.ChannelType,
					"error", err,
				)
				lastErr = err
				continue
			}
			log.Infow("payment_webhook_candidate_matched", "candidate_channel_id", channel.ID, "channel_type", channel.ChannelType)
			return s.commitVerifiedWebhook(&channel, result, log)
		}
		if lastErr == nil {
			lastErr = ErrPaymentProviderNotSupported
		}
		log.Warnw("payment_webhook_all_candidates_failed", "candidate_count", len(candidates), "last_error", lastErr)
		return nil, "", lastErr
	}

	channel, err := s.channelRepo.GetByID(input.ChannelID)
	if err != nil {
		log.Errorw("payment_webhook_channel_fetch_failed", "error", err)
		return nil, "", ErrPaymentUpdateFailed
	}
	if channel == nil {
		log.Warnw("payment_webhook_channel_not_found")
		return nil, "", ErrPaymentChannelNotFound
	}
	if strings.ToLower(strings.TrimSpace(channel.ProviderType)) != constants.PaymentProviderDujiaoPay {
		log.Warnw("payment_webhook_provider_mismatch",
			"provider_type", channel.ProviderType,
			"channel_type", channel.ChannelType,
		)
		return nil, "", ErrPaymentProviderNotSupported
	}

	result, err := s.tryParseWebhookWithChannel(channel, input)
	if err != nil {
		log.Warnw("payment_webhook_parse_failed", "error", err)
		return nil, "", err
	}
	return s.commitVerifiedWebhook(channel, result, log)
}

// handleWebhookViaRegistry 通过 Registry 路由 webhook 解析。
//
// channel_id 在 URL query 缺失时:
//   - 微信不允许 notify_url 携带 query 参数(微信官方 V3 规范),wechat webhook
//     必须支持遍历候选 channel,逐个用 api_v3_key 尝试 AES-GCM 解密验签;
//   - stripe 的 endpoint_secret 也具备同等的"试错验签"能力,顺带支持;
//   - paypal 的 webhook_id 校验缺乏自识别机制,必须强制 channel_id。
func (s *PaymentService) handleWebhookViaRegistry(
	input WebhookCallbackInput,
	expectedProviderType string,
	expectedChannelType string,
) (*paymentdomain.Payment, string, error) {
	log := paymentLogger(
		"provider", expectedChannelType,
		"channel_id", input.ChannelID,
		"body_size", len(input.Body),
	)

	if input.ChannelID == 0 {
		if !supportsBlindWebhookCandidateMatching(expectedChannelType) {
			log.Warnw("payment_webhook_invalid_channel_id")
			return nil, "", ErrPaymentInvalid
		}
		return s.handleWebhookByCandidateIteration(input, expectedProviderType, expectedChannelType, log)
	}

	channel, err := s.channelRepo.GetByID(input.ChannelID)
	if err != nil {
		log.Errorw("payment_webhook_channel_fetch_failed", "error", err)
		return nil, "", ErrPaymentUpdateFailed
	}
	if channel == nil {
		log.Warnw("payment_webhook_channel_not_found")
		return nil, "", ErrPaymentChannelNotFound
	}

	providerType := strings.ToLower(strings.TrimSpace(channel.ProviderType))
	channelType := strings.ToLower(strings.TrimSpace(channel.ChannelType))
	if providerType != expectedProviderType || channelType != expectedChannelType {
		log.Warnw("payment_webhook_provider_mismatch",
			"provider_type", channel.ProviderType,
			"channel_type", channel.ChannelType,
		)
		return nil, "", ErrPaymentProviderNotSupported
	}

	result, err := s.tryParseWebhookWithChannel(channel, input)
	if err != nil {
		log.Warnw("payment_webhook_parse_failed", "error", err)
		return nil, "", err
	}
	return s.commitVerifiedWebhook(channel, result, log)
}

// handleWebhookByCandidateIteration 在 channel_id 缺失时,按 expectedProvider+expectedChannel
// 拉取所有 active channel,挨个尝试解密验签;首个 ParseWebhook 成功的渠道即为目标渠道。
func (s *PaymentService) handleWebhookByCandidateIteration(
	input WebhookCallbackInput,
	expectedProviderType string,
	expectedChannelType string,
	log *zap.SugaredLogger,
) (*paymentdomain.Payment, string, error) {
	candidates, _, err := s.channelRepo.List(paymentcontract.ChannelListFilter{
		ProviderType: expectedProviderType,
		ChannelType:  expectedChannelType,
		ActiveOnly:   true,
	})
	if err != nil {
		log.Errorw("payment_webhook_candidates_list_failed", "error", err)
		return nil, "", ErrPaymentUpdateFailed
	}
	if len(candidates) == 0 {
		log.Warnw("payment_webhook_no_candidate_channel")
		return nil, "", ErrPaymentChannelNotFound
	}

	var lastErr error
	for i := range candidates {
		channel := candidates[i]
		result, err := s.tryParseWebhookWithChannel(&channel, input)
		if err != nil {
			log.Debugw("payment_webhook_candidate_parse_failed",
				"candidate_channel_id", channel.ID,
				"error", err,
			)
			lastErr = err
			continue
		}
		log.Infow("payment_webhook_candidate_matched", "candidate_channel_id", channel.ID)
		return s.commitVerifiedWebhook(&channel, result, log)
	}
	if lastErr == nil {
		lastErr = ErrPaymentProviderNotSupported
	}
	log.Warnw("payment_webhook_all_candidates_failed", "candidate_count", len(candidates), "last_error", lastErr)
	return nil, "", lastErr
}

// tryParseWebhookWithChannel 用指定 channel 的 config 尝试解析 webhook。
// 返回 error 表示该 channel 不匹配(签名/密钥校验失败或 capability 缺失),
// 由 caller 决定 retry 下一个候选还是终止。
func (s *PaymentService) tryParseWebhookWithChannel(
	channel *paymentdomain.PaymentChannel,
	input WebhookCallbackInput,
) (*paymentcontract.GatewayCallbackResult, error) {
	if s.paymentProviderRegistry == nil {
		return nil, ErrPaymentProviderNotSupported
	}
	p, ok := s.paymentProviderRegistry.Lookup(channel.ProviderType, channel.ChannelType)
	if !ok {
		return nil, ErrPaymentProviderNotSupported
	}
	webhooker, ok := p.(paymentcontract.GatewayWebhooker)
	if !ok {
		return nil, ErrPaymentProviderNotSupported
	}

	ctx, cancel := detachOutboundRequestContext(input.Context)
	defer cancel()

	result, err := webhooker.ParseWebhook(ctx, channel.ConfigJSON, input.Headers, input.Body, time.Now())
	if err != nil {
		return nil, mapProviderErrorToService(err)
	}
	return result, nil
}

// commitVerifiedWebhook 在 ParseWebhook 验签通过(已确认 channel 归属)后,
// 反查 payment 并落库。任何错误都是真实的业务/DB 错误,不再 retry 其他 channel。
func (s *PaymentService) commitVerifiedWebhook(
	channel *paymentdomain.PaymentChannel,
	result *paymentcontract.GatewayCallbackResult,
	log *zap.SugaredLogger,
) (*paymentdomain.Payment, string, error) {
	log.Infow("payment_webhook_parsed",
		"channel_id", channel.ID,
		"order_no", result.OrderNo,
		"provider_ref", result.ProviderRef,
		"status", result.Status,
	)

	// status 为空表示 adapter 判断该事件无需处理（不可识别的事件类型），直接忽略。
	if result.Status == "" {
		log.Infow("payment_webhook_status_ignored",
			"channel_id", channel.ID,
			"order_no", result.OrderNo,
			"provider_ref", result.ProviderRef,
		)
		return nil, "", nil
	}

	payment, err := s.findWebhookPayment(channel.ID, result)
	if err != nil {
		if errors.Is(err, ErrPaymentNotFound) {
			log.Infow("payment_webhook_payment_not_found",
				"channel_id", channel.ID,
				"order_no", result.OrderNo,
				"provider_ref", result.ProviderRef,
				"status", result.Status,
			)
			return nil, result.Status, nil
		}
		log.Warnw("payment_webhook_payment_lookup_failed",
			"channel_id", channel.ID,
			"order_no", result.OrderNo,
			"provider_ref", result.ProviderRef,
			"status", result.Status,
			"error", err,
		)
		return nil, result.Status, err
	}

	payload := jsonmap.JSON{}
	if result.Payload != nil {
		payload = result.Payload
	}
	verifiedLegacyCurrency := ""
	if channel.ProviderType == constants.PaymentProviderDujiaoPay &&
		result.Status == constants.PaymentStatusSuccess &&
		payment.Status != constants.PaymentStatusSuccess &&
		!strings.EqualFold(strings.TrimSpace(payment.Currency), strings.TrimSpace(result.Currency)) {
		if _, hasSnapshot := payment.ProviderPayload[paymentcontract.GatewayPayloadFiatCurrencySent]; !hasSnapshot {
			verifiedLegacyCurrency = strings.ToUpper(strings.TrimSpace(result.Currency))
			log.Warnw(
				"payment_webhook_legacy_dujiaopay_currency_adoption",
				"payment_id", payment.ID,
				"stored_currency", payment.Currency,
				"verified_currency", verifiedLegacyCurrency,
			)
		}
	}

	callbackInput := PaymentCallbackInput{
		PaymentID:   payment.ID,
		OrderNo:     result.OrderNo,
		ChannelID:   channel.ID,
		Status:      result.Status,
		ProviderRef: pickFirstNonEmpty(result.ProviderRef, payment.ProviderRef),
		Amount:      result.Amount,
		Currency:    strings.ToUpper(strings.TrimSpace(result.Currency)),
		PaidAt:      result.PaidAt,
		Payload:     payload,

		verifiedLegacyDujiaoPayCurrency: verifiedLegacyCurrency,
	}

	updated, err := s.HandleCallback(callbackInput)
	if err != nil {
		log.Errorw("payment_webhook_callback_apply_failed",
			"channel_id", channel.ID,
			"payment_id", payment.ID,
			"order_no", result.OrderNo,
			"provider_ref", result.ProviderRef,
			"status", result.Status,
			"error", err,
		)
		return nil, result.Status, err
	}
	log.Infow("payment_webhook_processed",
		"channel_id", channel.ID,
		"payment_id", updated.ID,
		"order_no", result.OrderNo,
		"provider_ref", result.ProviderRef,
		"status", updated.Status,
	)
	return updated, result.Status, nil
}

// supportsBlindWebhookCandidateMatching 标识哪些 channel_type 的 webhook 验签
// 具备"用任意 channel 的 config 试错即可确认归属"的能力。
//
// 微信(api_v3_key + AES-GCM auth tag)和 stripe(endpoint_secret + HMAC)
// 都满足:错配的密钥会在解密/验签阶段失败,正确的密钥才能成功;
// paypal 的 webhook 验签依赖 webhook_id 字段语义,无法盲匹配。
func supportsBlindWebhookCandidateMatching(channelType string) bool {
	switch strings.ToLower(strings.TrimSpace(channelType)) {
	case constants.PaymentChannelTypeWechat, constants.PaymentChannelTypeStripe:
		return true
	default:
		return false
	}
}

// findWebhookPayment 通过 webhook result 反查 payment。
// 优先用 OrderNo（= GatewayOrderNo，商户单号），次选 ProviderRef（网关流水号）。
func (s *PaymentService) findWebhookPayment(channelID uint, result *paymentcontract.GatewayCallbackResult) (*paymentdomain.Payment, error) {
	if result == nil {
		return nil, ErrPaymentNotFound
	}
	if orderNo := strings.TrimSpace(result.OrderNo); orderNo != "" {
		payment, err := s.paymentRepo.GetByGatewayOrderNo(orderNo)
		if err == nil && payment != nil && payment.ChannelID == channelID {
			return payment, nil
		}
	}
	if providerRef := strings.TrimSpace(result.ProviderRef); providerRef != "" {
		payment, err := s.paymentRepo.GetLatestByProviderRef(providerRef)
		if err == nil && payment != nil && payment.ChannelID == channelID {
			return payment, nil
		}
	}
	return nil, ErrPaymentNotFound
}

// HandleWechatWebhook 处理微信支付回调。
// P1.2c Task 6: 退化为 thin wrapper，通过 handleWebhookViaRegistry 路由解析。
func (s *PaymentService) HandleWechatWebhook(input WebhookCallbackInput) (*paymentdomain.Payment, string, error) {
	return s.handleWebhookViaRegistry(
		input,
		constants.PaymentProviderOfficial,
		constants.PaymentChannelTypeWechat,
	)
}

// HandleStripeWebhook 处理 Stripe webhook。
// P1.2c Task 6: 退化为 thin wrapper，通过 handleWebhookViaRegistry 路由解析。
func (s *PaymentService) HandleStripeWebhook(input WebhookCallbackInput) (*paymentdomain.Payment, string, error) {
	return s.handleWebhookViaRegistry(
		input,
		constants.PaymentProviderOfficial,
		constants.PaymentChannelTypeStripe,
	)
}

// HandleMoinCashWebhook 处理 moin.cash 独立 Webhook 回调（/api/v1/payments/webhook/moincash）。
//
// 支持可选 ?channel_id=<id>；未指定时按 provider_type=moincash 遍历启用渠道逐一 HMAC 验签匹配。
// 无论验签成功、签名错误、环境错配、金额错配、忽略事件还是异常，都会可靠落库 payment_webhook_logs。
func (s *PaymentService) HandleMoinCashWebhook(input WebhookCallbackInput) (*paymentdomain.Payment, string, error) {
	receivedAt := time.Now().UTC()
	log := paymentLogger(
		"provider", constants.PaymentProviderMoinCash,
		"channel_id", input.ChannelID,
		"body_size", len(input.Body),
	)

	probe := probeMoinCashWebhookEnvelope(input.Body)
	record := &paymentdomain.PaymentWebhookLog{
		ProviderType:       constants.PaymentProviderMoinCash,
		ChannelID:          input.ChannelID,
		OrderNo:            probe.OrderNo,
		EventID:            probe.EventID,
		EventType:          probe.EventType,
		PaymentEnvironment: probe.Environment,
		ClientIP:           truncateWebhookUTF8Bytes(strings.TrimSpace(input.ClientIP), 64),
		HeadersJSON:        sanitizeMoinCashWebhookHeaders(input.Headers),
		RawBody:            truncateWebhookUTF8Bytes(string(input.Body), maxWebhookLogBodyBytes),
		ReceivedAt:         receivedAt,
	}

	persistLog := func(verifyStatus string, httpStatus int, err error) {
		record.VerifyStatus = verifyStatus
		record.HTTPStatus = httpStatus
		if err != nil {
			record.ErrorMessage = truncateWebhookErrorMessage(err.Error())
		}
		if s.webhookLogRepo == nil {
			return
		}
		if createErr := s.webhookLogRepo.Create(record); createErr != nil {
			log.Warnw("moincash_webhook_log_persist_failed", "error", createErr)
		}
	}

	var (
		matchedChannel *paymentdomain.PaymentChannel
		parsed         *paymentcontract.GatewayCallbackResult
		parseErr       error
	)

	if input.ChannelID == 0 {
		candidates, _, err := s.channelRepo.List(paymentcontract.ChannelListFilter{
			ProviderType: constants.PaymentProviderMoinCash,
			ActiveOnly:   true,
		})
		if err != nil {
			log.Errorw("moincash_webhook_candidates_list_failed", "error", err)
			persistLog(paymentdomain.WebhookVerifyStatusError, http.StatusInternalServerError, ErrPaymentUpdateFailed)
			return nil, probe.EventType, ErrPaymentUpdateFailed
		}
		if len(candidates) == 0 {
			log.Warnw("moincash_webhook_no_candidate_channel")
			persistLog(paymentdomain.WebhookVerifyStatusError, http.StatusNotFound, ErrPaymentChannelNotFound)
			return nil, probe.EventType, ErrPaymentChannelNotFound
		}

		var envMismatchChannel *paymentdomain.PaymentChannel
		var envMismatchErr error
		for i := range candidates {
			ch := candidates[i]
			res, err := s.tryParseWebhookWithChannel(&ch, input)
			if err == nil {
				copied := ch
				matchedChannel = &copied
				parsed = res
				break
			}
			// 若报 env_mismatch，说明 HMAC 验签已经通过该渠道，只是事件环境与渠道环境冲突，立即锁定。
			if errors.Is(err, ErrPaymentWebhookEnvMismatch) {
				copied := ch
				envMismatchChannel = &copied
				envMismatchErr = err
				break
			}
			parseErr = err
		}
		if matchedChannel == nil {
			if envMismatchChannel != nil && envMismatchErr != nil {
				record.ChannelID = envMismatchChannel.ID
				if record.PaymentEnvironment == "" {
					record.PaymentEnvironment = envMismatchChannel.ResolvePaymentEnvironment()
				}
				log.Warnw("moincash_webhook_env_mismatch", "channel_id", envMismatchChannel.ID, "error", envMismatchErr)
				persistLog(paymentdomain.WebhookVerifyStatusEnvMismatch, http.StatusBadRequest, envMismatchErr)
				return nil, probe.EventType, envMismatchErr
			}
			if parseErr == nil {
				parseErr = ErrPaymentWebhookSignatureInvalid
			}
			status, code := classifyMoinCashWebhookError(parseErr)
			log.Warnw("moincash_webhook_all_candidates_failed", "candidate_count", len(candidates), "error", parseErr)
			persistLog(status, code, parseErr)
			return nil, probe.EventType, parseErr
		}
	} else {
		channel, err := s.channelRepo.GetByID(input.ChannelID)
		if err != nil {
			log.Errorw("moincash_webhook_channel_fetch_failed", "error", err)
			persistLog(paymentdomain.WebhookVerifyStatusError, http.StatusInternalServerError, ErrPaymentUpdateFailed)
			return nil, probe.EventType, ErrPaymentUpdateFailed
		}
		if channel == nil {
			log.Warnw("moincash_webhook_channel_not_found")
			persistLog(paymentdomain.WebhookVerifyStatusError, http.StatusNotFound, ErrPaymentChannelNotFound)
			return nil, probe.EventType, ErrPaymentChannelNotFound
		}
		if !strings.EqualFold(strings.TrimSpace(channel.ProviderType), constants.PaymentProviderMoinCash) {
			log.Warnw("moincash_webhook_provider_mismatch", "provider_type", channel.ProviderType)
			persistLog(paymentdomain.WebhookVerifyStatusError, http.StatusBadRequest, ErrPaymentProviderNotSupported)
			return nil, probe.EventType, ErrPaymentProviderNotSupported
		}
		if record.PaymentEnvironment == "" {
			record.PaymentEnvironment = channel.ResolvePaymentEnvironment()
		}

		res, err := s.tryParseWebhookWithChannel(channel, input)
		if err != nil {
			status, code := classifyMoinCashWebhookError(err)
			log.Warnw("moincash_webhook_parse_failed", "channel_id", channel.ID, "verify_status", status, "error", err)
			persistLog(status, code, err)
			return nil, probe.EventType, err
		}
		matchedChannel = channel
		parsed = res
	}

	record.ChannelID = matchedChannel.ID
	channelEnv := matchedChannel.ResolvePaymentEnvironment()
	if channelEnv == "live" || channelEnv == "sandbox" {
		record.PaymentEnvironment = channelEnv
	}
	eventType := probe.EventType
	if parsed != nil && parsed.Payload != nil {
		if rawType, ok := parsed.Payload["moincash_event_type"].(string); ok && strings.TrimSpace(rawType) != "" {
			eventType = strings.TrimSpace(rawType)
			record.EventType = eventType
		}
		if rawID, ok := parsed.Payload["moincash_event_id"].(string); ok && strings.TrimSpace(rawID) != "" {
			record.EventID = strings.TrimSpace(rawID)
		}
	}

	// 非入账事件（merchant.test / refund_updated / dispute_updated / payment_request.expired 等）验签通过后记日志并返回 200。
	if parsed == nil || strings.TrimSpace(parsed.Status) == "" {
		log.Infow("moincash_webhook_event_ignored", "channel_id", matchedChannel.ID, "event_type", eventType)
		persistLog(paymentdomain.WebhookVerifyStatusIgnored, http.StatusOK, nil)
		return nil, eventType, nil
	}

	payment, err := s.findMoinCashWebhookPayment(matchedChannel.ID, parsed)
	if err != nil {
		if errors.Is(err, ErrPaymentNotFound) {
			log.Infow("moincash_webhook_payment_not_found",
				"channel_id", matchedChannel.ID,
				"provider_ref", parsed.ProviderRef,
				"order_no", parsed.OrderNo,
			)
			record.ErrorMessage = "payment not found"
			persistLog(paymentdomain.WebhookVerifyStatusIgnored, http.StatusOK, nil)
			return nil, eventType, nil
		}
		status, code := classifyMoinCashWebhookError(err)
		log.Warnw("moincash_webhook_payment_lookup_failed", "channel_id", matchedChannel.ID, "error", err)
		persistLog(status, code, err)
		return nil, eventType, err
	}

	record.PaymentID = payment.ID
	if payment.OrderID > 0 && s.orderRepo != nil {
		if order, orderErr := s.orderRepo.GetByID(payment.OrderID); orderErr == nil && order != nil && strings.TrimSpace(order.OrderNo) != "" {
			record.OrderNo = strings.TrimSpace(order.OrderNo)
		}
	}
	if record.OrderNo == "" {
		record.OrderNo = strings.TrimSpace(payment.GatewayOrderNo)
	}

	// 支付单已冻结的环境与渠道环境强一致校验。
	if frozenEnv := payment.FrozenPaymentEnvironment(); (frozenEnv == "live" || frozenEnv == "sandbox") &&
		(channelEnv == "live" || channelEnv == "sandbox") && frozenEnv != channelEnv {
		envErr := fmt.Errorf("%w: payment frozen environment %q mismatches channel environment %q", ErrPaymentWebhookEnvMismatch, frozenEnv, channelEnv)
		log.Warnw("moincash_webhook_frozen_env_mismatch", "payment_id", payment.ID, "frozen_env", frozenEnv, "channel_env", channelEnv)
		persistLog(paymentdomain.WebhookVerifyStatusEnvMismatch, http.StatusBadRequest, envErr)
		return nil, eventType, envErr
	}

	payload := jsonmap.JSON{}
	if parsed.Payload != nil {
		payload = parsed.Payload
	}
	callbackInput := PaymentCallbackInput{
		PaymentID:   payment.ID,
		OrderNo:     parsed.OrderNo,
		ChannelID:   matchedChannel.ID,
		Status:      parsed.Status,
		ProviderRef: pickFirstNonEmpty(parsed.ProviderRef, payment.ProviderRef),
		Amount:      parsed.Amount,
		Currency:    strings.ToUpper(strings.TrimSpace(parsed.Currency)),
		PaidAt:      parsed.PaidAt,
		Payload:     payload,
	}

	updated, err := s.HandleCallback(callbackInput)
	if err != nil {
		status, code := classifyMoinCashWebhookError(err)
		log.Warnw("moincash_webhook_callback_apply_failed",
			"channel_id", matchedChannel.ID,
			"payment_id", payment.ID,
			"verify_status", status,
			"error", err,
		)
		persistLog(status, code, err)
		return nil, eventType, err
	}

	persistLog(paymentdomain.WebhookVerifyStatusVerified, http.StatusOK, nil)
	log.Infow("moincash_webhook_processed",
		"channel_id", matchedChannel.ID,
		"payment_id", updated.ID,
		"event_type", eventType,
		"status", updated.Status,
	)
	return updated, eventType, nil
}

// findMoinCashWebhookPayment 严格按 moin.cash 契约定位支付单：
// 优先以 ProviderRef（paymentRequestId 回退 orderId）匹配，再回退 gateway_order_no；
// 若 webhook metadata 中携带 gateway_order_no，则必须与支付单 GatewayOrderNo 严格相等。
func (s *PaymentService) findMoinCashWebhookPayment(channelID uint, result *paymentcontract.GatewayCallbackResult) (*paymentdomain.Payment, error) {
	if result == nil {
		return nil, ErrPaymentNotFound
	}
	var payment *paymentdomain.Payment
	if providerRef := strings.TrimSpace(result.ProviderRef); providerRef != "" {
		found, err := s.paymentRepo.GetLatestByProviderRef(providerRef)
		if err != nil {
			return nil, ErrPaymentUpdateFailed
		}
		if found != nil && found.ChannelID == channelID {
			payment = found
		}
	}
	metaGatewayOrderNo := strings.TrimSpace(result.OrderNo)
	if payment == nil && metaGatewayOrderNo != "" {
		found, err := s.paymentRepo.GetByGatewayOrderNo(metaGatewayOrderNo)
		if err != nil {
			return nil, ErrPaymentUpdateFailed
		}
		if found != nil && found.ChannelID == channelID {
			payment = found
		}
	}
	if payment == nil {
		return nil, ErrPaymentNotFound
	}
	if metaGatewayOrderNo != "" && strings.TrimSpace(payment.GatewayOrderNo) != "" &&
		strings.TrimSpace(payment.GatewayOrderNo) != metaGatewayOrderNo {
		return nil, fmt.Errorf("%w: webhook metadata gateway_order_no mismatch", ErrPaymentInvalid)
	}
	return payment, nil
}

func classifyMoinCashWebhookError(err error) (verifyStatus string, httpStatus int) {
	switch {
	case errors.Is(err, ErrPaymentWebhookSignatureInvalid):
		return paymentdomain.WebhookVerifyStatusSignatureInvalid, http.StatusUnauthorized
	case errors.Is(err, ErrPaymentWebhookEnvMismatch):
		return paymentdomain.WebhookVerifyStatusEnvMismatch, http.StatusBadRequest
	case errors.Is(err, ErrPaymentAmountMismatch), errors.Is(err, ErrPaymentCurrencyMismatch):
		return paymentdomain.WebhookVerifyStatusAmountMismatch, http.StatusBadRequest
	case errors.Is(err, ErrPaymentChannelNotFound):
		return paymentdomain.WebhookVerifyStatusError, http.StatusNotFound
	case errors.Is(err, ErrPaymentInvalid),
		errors.Is(err, ErrPaymentStatusInvalid),
		errors.Is(err, ErrPaymentProviderNotSupported),
		errors.Is(err, ErrPaymentChannelConfigInvalid),
		errors.Is(err, ErrPaymentGatewayResponseInvalid):
		return paymentdomain.WebhookVerifyStatusError, http.StatusBadRequest
	default:
		return paymentdomain.WebhookVerifyStatusError, http.StatusInternalServerError
	}
}

type webhookEnvelopeProbe struct {
	EventID     string
	EventType   string
	Environment string
	OrderNo     string
}

func probeMoinCashWebhookEnvelope(body []byte) webhookEnvelopeProbe {
	if len(body) == 0 {
		return webhookEnvelopeProbe{}
	}
	var parsed struct {
		ID   string `json:"id"`
		Type string `json:"type"`
		Data struct {
			Environment string                 `json:"environment"`
			Metadata    map[string]interface{} `json:"metadata"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return webhookEnvelopeProbe{}
	}
	orderNo := ""
	if parsed.Data.Metadata != nil {
		for _, key := range []string{"order_no", "gateway_order_no"} {
			if raw, ok := parsed.Data.Metadata[key]; ok && raw != nil {
				if v := strings.TrimSpace(fmt.Sprint(raw)); v != "" {
					orderNo = v
					break
				}
			}
		}
	}
	return webhookEnvelopeProbe{
		EventID:     truncateWebhookUTF8Bytes(strings.TrimSpace(parsed.ID), 128),
		EventType:   truncateWebhookUTF8Bytes(strings.TrimSpace(parsed.Type), 64),
		Environment: truncateWebhookUTF8Bytes(strings.ToLower(strings.TrimSpace(parsed.Data.Environment)), 16),
		OrderNo:     truncateWebhookUTF8Bytes(orderNo, 64),
	}
}

// sanitizeMoinCashWebhookHeaders 仅保留安全白名单请求头，绝不存明文密钥、Cookie 或 Authorization。
// 对 X-Cash-Signature 保留时间戳并将签名段掩码为 ****<last4>。
func sanitizeMoinCashWebhookHeaders(headers map[string]string) jsonmap.JSON {
	out := jsonmap.JSON{}
	if len(headers) == 0 {
		return out
	}
	allowed := map[string]string{
		"content-type":     "Content-Type",
		"user-agent":       "User-Agent",
		"x-request-id":     "X-Request-Id",
		"x-trace-id":       "X-Trace-Id",
		"cf-ray":           "CF-Ray",
		"cf-ipcountry":     "CF-IPCountry",
		"x-cash-signature": "X-Cash-Signature",
	}
	for k, v := range headers {
		canonical, ok := allowed[strings.ToLower(strings.TrimSpace(k))]
		if !ok {
			continue
		}
		val := strings.TrimSpace(v)
		if val == "" {
			continue
		}
		if canonical == "X-Cash-Signature" {
			out[canonical] = maskCashSignatureValue(val)
			continue
		}
		out[canonical] = truncateWebhookUTF8Bytes(val, 256)
	}
	return out
}

func maskCashSignatureValue(raw string) string {
	parts := strings.Split(strings.TrimSpace(raw), ",")
	masked := make([]string, 0, len(parts))
	for _, part := range parts {
		kv := strings.SplitN(strings.TrimSpace(part), "=", 2)
		if len(kv) != 2 {
			continue
		}
		k := strings.TrimSpace(kv[0])
		v := strings.TrimSpace(kv[1])
		if strings.EqualFold(k, "t") {
			masked = append(masked, "t="+v)
			continue
		}
		if len(v) > 4 {
			masked = append(masked, k+"=****"+v[len(v)-4:])
		} else if v != "" {
			masked = append(masked, k+"=****")
		}
	}
	return strings.Join(masked, ",")
}

func truncateWebhookUTF8Bytes(s string, maxBytes int) string {
	if maxBytes <= 0 || len(s) <= maxBytes {
		return s
	}
	b := []byte(s[:maxBytes])
	for len(b) > 0 && !utf8.Valid(b) {
		b = b[:len(b)-1]
	}
	return string(b)
}

func truncateWebhookErrorMessage(msg string) string {
	trimmed := strings.TrimSpace(msg)
	if utf8.RuneCountInString(trimmed) <= maxWebhookLogErrorMsgRunes {
		return trimmed
	}
	runes := []rune(trimmed)
	return string(runes[:maxWebhookLogErrorMsgRunes])
}

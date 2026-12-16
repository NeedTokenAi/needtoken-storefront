package statusemail

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/dujiao-next/internal/config"
	"github.com/dujiao-next/internal/constants"
	"github.com/dujiao-next/internal/htmltext"
	"github.com/dujiao-next/internal/logger"
	usercontract "github.com/dujiao-next/internal/modules/identity/user/contract"
	notificationcontract "github.com/dujiao-next/internal/modules/notification/contract"
	orderrefund "github.com/dujiao-next/internal/modules/order/application/refund"
	orderdomain "github.com/dujiao-next/internal/modules/order/domain"
	settingsapp "github.com/dujiao-next/internal/modules/settings/application"
	settingsmessaging "github.com/dujiao-next/internal/modules/settings/schema/messaging"
	"github.com/dujiao-next/internal/queue"
	"github.com/dujiao-next/internal/shared/asyncfallback"
	"github.com/dujiao-next/internal/shared/jsonmap"
	"github.com/dujiao-next/internal/shared/mailbrand"
	"github.com/dujiao-next/internal/telegramidentity"
	"github.com/hibiken/asynq"
)

// OrderReader 读取订单完整信息（含子订单与订单项）。
type OrderReader interface {
	GetByID(id uint) (*orderdomain.Order, error)
}

// Sender 发送订单状态邮件。
type Sender interface {
	SendOrderStatusEmailWithTemplate(toEmail string, input notificationcontract.OrderStatusEmailInput, locale string, customTemplate *settingsmessaging.OrderEmailTemplateSetting) error
}

// RefundDetailsResolver 解析退款邮件所需金额与原因。
type RefundDetailsResolver interface {
	ResolveOrderStatusEmailRefundDetails(order *orderdomain.Order, refundRecordID uint) (orderrefund.OrderStatusEmailRefundDetails, error)
}

// Options 配置无队列降级时的订单状态邮件发送器。
type Options struct {
	Orders             OrderReader
	Users              usercontract.Store
	Settings           *settingsapp.Service
	DefaultEmailConfig config.EmailConfig
	Sender             Sender
	BrandResolver      mailbrand.Resolver
	RefundResolver     RefundDetailsResolver
}

// Dispatcher 在无 Redis 队列模式下复用与 Worker 一致的规则发送订单状态邮件。
type Dispatcher struct {
	opts Options
}

// NewDispatcher 创建订单状态邮件分发器。
func NewDispatcher(opts Options) *Dispatcher {
	return &Dispatcher{opts: opts}
}

// Dispatch 执行一次订单状态邮件发送（供受控异步 worker 在 10s 超时上下文中调用）。
func (d *Dispatcher) Dispatch(ctx context.Context, payload queue.OrderStatusEmailPayload) error {
	if d == nil || payload.OrderID == 0 {
		return nil
	}
	payloadStatus := strings.TrimSpace(payload.Status)
	if payloadStatus == constants.OrderStatusCanceled {
		return nil
	}
	if d.opts.Settings != nil {
		smtpSetting, smtpErr := d.opts.Settings.GetSMTPSetting(d.opts.DefaultEmailConfig)
		if smtpErr != nil {
			logger.Warnw("order_status_email_fallback_load_smtp_failed", "order_id", payload.OrderID, "error", smtpErr)
			return nil
		}
		if !smtpSetting.Enabled || !smtpSetting.OrderNotificationEnabled {
			return nil
		}
	}
	if d.opts.Orders == nil || d.opts.Sender == nil {
		return nil
	}
	order, err := d.opts.Orders.GetByID(payload.OrderID)
	if err != nil {
		return err
	}
	if order == nil {
		return nil
	}
	status := payloadStatus
	if status == "" {
		status = strings.TrimSpace(order.Status)
	}
	if status == constants.OrderStatusCanceled {
		return nil
	}

	var receiverEmail, locale string
	if order.UserID != 0 {
		if d.opts.Users == nil {
			return nil
		}
		user, err := d.opts.Users.GetByID(order.UserID)
		if err != nil {
			return err
		}
		if user != nil {
			receiverEmail = strings.TrimSpace(user.Email)
			locale = strings.TrimSpace(user.Locale)
		}
	} else {
		receiverEmail = strings.TrimSpace(order.GuestEmail)
		locale = strings.TrimSpace(order.GuestLocale)
	}
	if receiverEmail == "" || telegramidentity.IsPlaceholderEmail(receiverEmail) {
		return nil
	}

	var tmplSetting *settingsmessaging.OrderEmailTemplateSetting
	if d.opts.Settings != nil {
		setting, tmplErr := d.opts.Settings.GetOrderEmailTemplateSetting()
		if tmplErr != nil {
			logger.Warnw("order_status_email_fallback_load_template_failed", "order_id", order.ID, "error", tmplErr)
		} else {
			tmplSetting = &setting
		}
	}

	emailBrand, err := d.resolveBrand(ctx, order)
	if err != nil {
		return err
	}

	var refundDetails orderrefund.OrderStatusEmailRefundDetails
	if d.opts.RefundResolver != nil {
		details, refundErr := d.opts.RefundResolver.ResolveOrderStatusEmailRefundDetails(order, payload.RefundRecordID)
		if refundErr != nil {
			logger.Warnw("order_status_email_fallback_resolve_refund_failed",
				"order_id", order.ID,
				"refund_record_id", payload.RefundRecordID,
				"error", refundErr,
			)
		} else {
			refundDetails = details
		}
	}

	input := notificationcontract.OrderStatusEmailInput{
		OrderNo:      order.OrderNo,
		Status:       status,
		Amount:       order.TotalAmount,
		RefundAmount: refundDetails.Amount,
		RefundReason: refundDetails.Reason,
		Currency:     order.Currency,
		SiteName:     emailBrand.SiteName,
		SiteURL:      emailBrand.SiteURL,
		IsGuest:      order.UserID == 0,
		MailBrand:    emailBrand,
	}
	if status == constants.OrderStatusDelivered || status == constants.OrderStatusCompleted {
		input.Instructions = buildInstructionsText(order, locale)
	}

	if err := d.opts.Sender.SendOrderStatusEmailWithTemplate(receiverEmail, input, locale, tmplSetting); err != nil {
		if errors.Is(err, notificationcontract.ErrEmailServiceDisabled) ||
			errors.Is(err, notificationcontract.ErrEmailNotConfigured) ||
			errors.Is(err, notificationcontract.ErrInvalidEmail) {
			return nil
		}
		return err
	}
	return nil
}

func (d *Dispatcher) resolveBrand(ctx context.Context, order *orderdomain.Order) (mailbrand.Brand, error) {
	if order == nil {
		return mailbrand.Brand{}, nil
	}
	scope := mailbrand.Scope{}
	if order.ResellerID != nil {
		scope.ResellerID = order.ResellerID
		scope.Host = order.ResellerDomain
	}
	if d.opts.BrandResolver != nil {
		return d.opts.BrandResolver.ResolveEmailBrand(ctx, scope)
	}
	if order.ResellerID != nil {
		return mailbrand.ResellerFallback(order.ResellerDomain), nil
	}
	if d.opts.Settings != nil {
		brand, err := d.opts.Settings.GetSiteBrand()
		if err != nil {
			return mailbrand.Brand{}, err
		}
		return mailbrand.Brand{
			SiteName: strings.TrimSpace(brand.SiteName),
			SiteURL:  strings.TrimRight(strings.TrimSpace(brand.SiteURL), "/"),
		}, nil
	}
	return mailbrand.Brand{}, nil
}

func buildInstructionsText(order *orderdomain.Order, locale string) string {
	if order == nil {
		return ""
	}
	seen := make(map[string]struct{})
	var parts []string
	add := func(raw jsonmap.JSON) {
		text := localizedText(raw, locale)
		if text == "" {
			return
		}
		plain := htmltext.StripToPlainText(text)
		if plain == "" {
			return
		}
		if _, ok := seen[plain]; ok {
			return
		}
		seen[plain] = struct{}{}
		parts = append(parts, plain)
	}
	for _, item := range order.Items {
		add(item.InstructionsJSON)
	}
	for _, child := range order.Children {
		for _, item := range child.Items {
			add(item.InstructionsJSON)
		}
	}
	return strings.Join(parts, "\n\n")
}

func localizedText(raw jsonmap.JSON, locale string) string {
	if len(raw) == 0 {
		return ""
	}
	candidates := []string{strings.TrimSpace(locale), "zh-CN", "en-US", "zh-TW"}
	for _, key := range candidates {
		if key == "" {
			continue
		}
		if value, ok := raw[key]; ok {
			if s, ok := value.(string); ok {
				if trimmed := strings.TrimSpace(s); trimmed != "" {
					return trimmed
				}
			}
		}
	}
	return ""
}

// FallbackQueue 为采购生命周期、后台退款等直接持有 queue.Client 的入口提供无队列异步邮件降级。
type FallbackQueue struct {
	client   *queue.Client
	fallback func(ctx context.Context, payload queue.OrderStatusEmailPayload) error
	runner   *asyncfallback.Runner
}

// NewFallbackQueue 创建带无队列受控异步降级能力的订单状态邮件队列适配器。
func NewFallbackQueue(client *queue.Client, fallback func(ctx context.Context, payload queue.OrderStatusEmailPayload) error) *FallbackQueue {
	return &FallbackQueue{
		client:   client,
		fallback: fallback,
		runner: asyncfallback.New(asyncfallback.Options{
			MaxConcurrency: 4,
			QueueSize:      128,
			Timeout:        10 * time.Second,
			OnError: func(name string, err error) {
				logger.Warnw("order_status_email_fallback_send_failed", "task", name, "error", err)
			},
			OnPanic: func(name string, recovered any, stack []byte) {
				logger.Errorw("order_status_email_fallback_panic", "task", name, "panic", recovered, "stack", string(stack))
			},
			OnDrop: func(name string) {
				logger.Warnw("order_status_email_fallback_dropped", "task", name)
			},
		}),
	}
}

// EnqueueOrderStatusEmail 在队列启用时入队，在队列关闭时通过受控异步 goroutine 发送状态邮件。
func (q *FallbackQueue) EnqueueOrderStatusEmail(payload queue.OrderStatusEmailPayload, opts ...asynq.Option) error {
	if q == nil {
		return nil
	}
	if q.client != nil && q.client.Enabled() {
		return q.client.EnqueueOrderStatusEmail(payload, opts...)
	}
	if q.fallback == nil || q.runner == nil {
		return nil
	}
	taskName := fmt.Sprintf("order_status_email:%d:%s", payload.OrderID, strings.TrimSpace(payload.Status))
	q.runner.Submit(taskName, func(ctx context.Context) error {
		return q.fallback(ctx, payload)
	})
	return nil
}

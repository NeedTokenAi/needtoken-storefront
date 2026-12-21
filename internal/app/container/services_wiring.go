package container

import (
	"fmt"
	"strings"

	"github.com/dujiao-next/internal/constants"
	"github.com/dujiao-next/internal/logger"
	usercontract "github.com/dujiao-next/internal/modules/identity/user/contract"
	notificationformat "github.com/dujiao-next/internal/modules/notification/application/format"
	notificationcontract "github.com/dujiao-next/internal/modules/notification/contract"
	orderapp "github.com/dujiao-next/internal/modules/order/application"
	orderdomain "github.com/dujiao-next/internal/modules/order/domain"
	settingsapp "github.com/dujiao-next/internal/modules/settings/application"
	settingsmessaging "github.com/dujiao-next/internal/modules/settings/schema/messaging"
	"github.com/dujiao-next/internal/shared/jsonmap"
	"github.com/shopspring/decimal"
)

// wireServiceDependencies 收口构造后才能建立的双向或延迟依赖。
func (c *Container) wireServiceDependencies() {
	c.UserAuthService.SetMemberLevelService(c.MemberLevelService)
	c.OrderRefundService.SetResellerAccounting(c.ResellerAccountingLedger)
	c.PaymentService.SetMemberLevelService(c.MemberLevelService)
	c.PaymentService.SetProcurementService(c.ProcurementOrderService)
	c.PaymentService.SetDownstreamCallbackService(c.DownstreamCallbackService)
	c.FulfillmentService.SetDownstreamCallbackService(c.DownstreamCallbackService)
	if c.OrderService != nil {
		c.OrderService.SetProcurementCreator(c.ProcurementOrderService)
		if c.NotificationService != nil {
			c.OrderService.SetManualFulfillmentNotifier(&orderManualFulfillmentNotifier{
				notifications: c.NotificationService,
				settings:      c.SettingService,
				users:         c.UserStore,
			})
		}
	}
}

type orderManualFulfillmentNotifier struct {
	notifications interface {
		Enqueue(input notificationcontract.EnqueueInput) error
	}
	settings *settingsapp.Service
	users    usercontract.Store
}

func (n *orderManualFulfillmentNotifier) EnqueueManualFulfillmentPending(order *orderdomain.Order, parent *orderdomain.Order) {
	if n == nil || n.notifications == nil || order == nil {
		return
	}
	locale := constants.LocaleZhCN
	if n.settings != nil {
		if setting, err := n.settings.GetNotificationCenterSetting(); err == nil {
			locale = settingsmessaging.NormalizeNotificationLocale(setting.DefaultLocale)
		}
	}
	customerEmail := strings.TrimSpace(order.GuestEmail)
	customerLabel := customerEmail
	customerType := "guest"
	if order.UserID > 0 {
		customerType = "registered"
		if n.users != nil {
			if user, err := n.users.GetByID(order.UserID); err == nil && user != nil {
				if email := strings.TrimSpace(user.Email); email != "" {
					customerEmail = email
				}
				displayName := strings.TrimSpace(user.DisplayName)
				switch {
				case displayName != "" && customerEmail != "":
					customerLabel = displayName + " <" + customerEmail + ">"
				case customerEmail != "":
					customerLabel = customerEmail
				case displayName != "":
					customerLabel = displayName
				}
			}
		}
		if customerLabel == "" {
			customerLabel = fmt.Sprintf("user#%d", order.UserID)
		}
	}
	orderCopy := *order
	orderapp.FillOrderItemsFromChildren(&orderCopy)
	itemsSummary, fulfillmentItemsSummary, counts := notificationformat.BuildOrderItemSummaries(orderCopy.Items, locale)
	paymentChannel := ""
	if order.WalletPaidAmount.Decimal.GreaterThan(decimal.Zero) && order.OnlinePaidAmount.Decimal.LessThanOrEqual(decimal.Zero) {
		paymentChannel = constants.PaymentProviderWallet + "/" + constants.PaymentChannelTypeBalance
	}
	payload := jsonmap.JSON{
		"order_id":                  fmt.Sprintf("%d", order.ID),
		"order_no":                  strings.TrimSpace(order.OrderNo),
		"user_id":                   fmt.Sprintf("%d", order.UserID),
		"guest_email":               strings.TrimSpace(order.GuestEmail),
		"amount":                    order.TotalAmount.String(),
		"currency":                  strings.ToUpper(strings.TrimSpace(order.Currency)),
		"order_status":              strings.TrimSpace(order.Status),
		"customer_email":            customerEmail,
		"customer_label":            customerLabel,
		"customer_type":             customerType,
		"items_summary":             itemsSummary,
		"fulfillment_items_summary": fulfillmentItemsSummary,
		"delivery_summary":          notificationformat.BuildDeliverySummary(locale, counts),
		"item_count":                fmt.Sprintf("%d", counts.Total),
		"auto_item_count":           fmt.Sprintf("%d", counts.Auto),
		"manual_item_count":         fmt.Sprintf("%d", counts.Manual),
		"upstream_item_count":       fmt.Sprintf("%d", counts.Upstream),
		"payment_channel":           paymentChannel,
	}
	if parent != nil {
		payload["parent_order_id"] = fmt.Sprintf("%d", parent.ID)
		payload["parent_order_no"] = strings.TrimSpace(parent.OrderNo)
	}
	if err := n.notifications.Enqueue(notificationcontract.EnqueueInput{
		EventType: constants.NotificationEventManualFulfillmentPending,
		BizType:   constants.NotificationBizTypeOrder,
		BizID:     order.ID,
		Data:      payload,
	}); err != nil {
		logger.Warnw("postpay_manual_form_notification_enqueue_failed",
			"order_id", order.ID,
			"order_no", order.OrderNo,
			"error", err,
		)
	}
}

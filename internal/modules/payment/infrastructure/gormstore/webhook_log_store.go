package gormstore

import (
	"strings"
	"time"

	paymentcontract "github.com/dujiao-next/internal/modules/payment/contract"
	paymentdomain "github.com/dujiao-next/internal/modules/payment/domain"
	"github.com/dujiao-next/internal/persistence/gormutil"

	"gorm.io/gorm"
)

// WebhookLogStore 是 payment_webhook_logs 的 GORM 仓储实现。
type WebhookLogStore struct {
	db *gorm.DB
}

// NewWebhookLogStore 创建 Webhook 日志仓储。
func NewWebhookLogStore(db *gorm.DB) *WebhookLogStore {
	return &WebhookLogStore{db: db}
}

var _ paymentcontract.WebhookLogStore = (*WebhookLogStore)(nil)

func (r *WebhookLogStore) Create(record *paymentdomain.PaymentWebhookLog) error {
	if r == nil || r.db == nil || record == nil {
		return nil
	}
	if record.ReceivedAt.IsZero() {
		record.ReceivedAt = time.Now().UTC()
	}
	return r.db.Create(record).Error
}

func (r *WebhookLogStore) List(filter paymentcontract.WebhookLogListFilter) ([]paymentdomain.PaymentWebhookLog, int64, error) {
	if r == nil || r.db == nil {
		return []paymentdomain.PaymentWebhookLog{}, 0, nil
	}
	query := r.db.Model(&paymentdomain.PaymentWebhookLog{})

	if provider := strings.ToLower(strings.TrimSpace(filter.ProviderType)); provider != "" {
		query = query.Where("provider_type = ?", provider)
	}
	if filter.ChannelID != 0 {
		query = query.Where("channel_id = ?", filter.ChannelID)
	}
	if orderNo := strings.TrimSpace(filter.OrderNo); orderNo != "" {
		query = query.Where("order_no = ?", orderNo)
	}
	if eventID := strings.TrimSpace(filter.EventID); eventID != "" {
		query = query.Where("event_id = ?", eventID)
	}
	if status := strings.ToLower(strings.TrimSpace(filter.VerifyStatus)); status != "" {
		query = query.Where("verify_status = ?", status)
	}

	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}

	page, pageSize := filter.Page, filter.PageSize
	if page < 1 {
		page = 1
	}
	if pageSize <= 0 {
		pageSize = 20
	}
	if pageSize > 200 {
		pageSize = 200
	}
	query = gormutil.ApplyPagination(query, page, pageSize)

	var rows []paymentdomain.PaymentWebhookLog
	if err := query.Order("id desc").Find(&rows).Error; err != nil {
		return nil, 0, err
	}
	return rows, total, nil
}

func (r *WebhookLogStore) GetLatestByPaymentIDs(paymentIDs []uint) (map[uint]paymentdomain.PaymentWebhookLog, error) {
	result := make(map[uint]paymentdomain.PaymentWebhookLog)
	if r == nil || r.db == nil || len(paymentIDs) == 0 {
		return result, nil
	}
	var rows []paymentdomain.PaymentWebhookLog
	if err := r.db.Where("payment_id IN ?", paymentIDs).Order("id desc").Find(&rows).Error; err != nil {
		return nil, err
	}
	for _, row := range rows {
		if row.PaymentID == 0 {
			continue
		}
		if _, exists := result[row.PaymentID]; !exists {
			result[row.PaymentID] = row
		}
	}
	return result, nil
}

package gormstore

import (
	"errors"
	"strings"
	"time"

	redemptioncontract "github.com/dujiao-next/internal/modules/redemption/contract"
	redemptiondomain "github.com/dujiao-next/internal/modules/redemption/domain"
	"github.com/dujiao-next/internal/persistence/gormutil"

	"gorm.io/gorm"
)

// Store 实现核销卡密与批次表的 GORM 持久化，同时兼容 SQLite 与 PostgreSQL。
type Store struct {
	db *gorm.DB
}

var _ redemptioncontract.Repository = (*Store)(nil)

// New 创建核销卡密存储实例。
func New(db *gorm.DB) *Store {
	return &Store{db: db}
}

// WithTx 将存储绑定到已开启的事务句柄。
func (s *Store) WithTx(tx *gorm.DB) *Store {
	if tx == nil {
		return s
	}
	return &Store{db: tx}
}

// Transaction 开启数据库事务（用于跨模块工作单元协调）。
func (s *Store) Transaction(fn func(tx *gorm.DB) error) error {
	if s == nil || s.db == nil || fn == nil {
		return nil
	}
	return s.db.Transaction(fn)
}

// CreateBatchWithVouchers 原子写入批次和整批脱敏/哈希卡密（绝不保存卡密明文）。
func (s *Store) CreateBatchWithVouchers(batch *redemptiondomain.RedemptionBatch, vouchers []redemptiondomain.RedemptionVoucher) error {
	if batch == nil {
		return redemptioncontract.ErrInvalidInput
	}
	return s.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(batch).Error; err != nil {
			return err
		}
		if len(vouchers) == 0 {
			return nil
		}
		for i := range vouchers {
			vouchers[i].BatchID = batch.ID
			vouchers[i].BatchNo = batch.BatchNo
		}
		return tx.CreateInBatches(&vouchers, 100).Error
	})
}

// GetVoucherByCodeHash 按 SHA-256 哈希精确查询卡密。
func (s *Store) GetVoucherByCodeHash(codeHash string) (*redemptiondomain.RedemptionVoucher, error) {
	hash := strings.ToLower(strings.TrimSpace(codeHash))
	if hash == "" {
		return nil, nil
	}
	var row redemptiondomain.RedemptionVoucher
	if err := s.db.Where("code_hash = ? AND deleted_at IS NULL", hash).First(&row).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &row, nil
}

// GetVoucherByID 按主键查询卡密。
func (s *Store) GetVoucherByID(id uint) (*redemptiondomain.RedemptionVoucher, error) {
	if id == 0 {
		return nil, nil
	}
	var row redemptiondomain.RedemptionVoucher
	if err := s.db.Where("id = ? AND deleted_at IS NULL", id).First(&row).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &row, nil
}

// GetVoucherByIdempotencyKey 按核销幂等键查询卡密。
func (s *Store) GetVoucherByIdempotencyKey(key string) (*redemptiondomain.RedemptionVoucher, error) {
	trimmed := strings.TrimSpace(key)
	if trimmed == "" {
		return nil, nil
	}
	var row redemptiondomain.RedemptionVoucher
	if err := s.db.Where("redeem_idempotency_key = ? AND deleted_at IS NULL", trimmed).First(&row).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &row, nil
}

// GetVouchersByCodeHashes 批量按哈希查询卡密（用于公开批量查卡状态）。
func (s *Store) GetVouchersByCodeHashes(hashes []string) ([]redemptiondomain.RedemptionVoucher, error) {
	if len(hashes) == 0 {
		return []redemptiondomain.RedemptionVoucher{}, nil
	}
	var rows []redemptiondomain.RedemptionVoucher
	if err := s.db.Where("code_hash IN ? AND deleted_at IS NULL", hashes).Find(&rows).Error; err != nil {
		return nil, err
	}
	return rows, nil
}

// GetBatchByNo 按批次号查询批次。
func (s *Store) GetBatchByNo(batchNo string) (*redemptiondomain.RedemptionBatch, error) {
	trimmed := strings.TrimSpace(batchNo)
	if trimmed == "" {
		return nil, nil
	}
	var row redemptiondomain.RedemptionBatch
	if err := s.db.Where("batch_no = ? AND deleted_at IS NULL", trimmed).First(&row).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &row, nil
}

// GetBatchesByIDs 批量读取批次元数据。
func (s *Store) GetBatchesByIDs(ids []uint) (map[uint]redemptiondomain.RedemptionBatch, error) {
	result := make(map[uint]redemptiondomain.RedemptionBatch, len(ids))
	if len(ids) == 0 {
		return result, nil
	}
	var rows []redemptiondomain.RedemptionBatch
	if err := s.db.Where("id IN ? AND deleted_at IS NULL", ids).Find(&rows).Error; err != nil {
		return nil, err
	}
	for _, row := range rows {
		result[row.ID] = row
	}
	return result, nil
}

// ListVouchers 分页查询卡密台账并返回筛选维度下的汇总统计。
func (s *Store) ListVouchers(filter redemptioncontract.VoucherListFilter, now time.Time) ([]redemptiondomain.RedemptionVoucher, int64, redemptioncontract.VoucherStats, error) {
	utcNow := now.UTC()
	base := s.db.Model(&redemptiondomain.RedemptionVoucher{}).Where("deleted_at IS NULL")
	if batchNo := strings.TrimSpace(filter.BatchNo); batchNo != "" {
		base = base.Where("batch_no = ?", batchNo)
	}
	if filter.ProductID > 0 {
		base = base.Where("product_id = ?", filter.ProductID)
	}
	if filter.SKUID > 0 {
		base = base.Where("sku_id = ?", filter.SKUID)
	}
	if tag := strings.TrimSpace(filter.ChannelTag); tag != "" {
		base = base.Where("channel_tag = ?", tag)
	}
	if env := strings.ToLower(strings.TrimSpace(filter.PaymentEnvironment)); env != "" {
		base = base.Where("payment_environment = ?", env)
	}
	if kw := strings.ToLower(strings.TrimSpace(filter.Keyword)); kw != "" {
		like := "%" + kw + "%"
		base = base.Where(
			"(LOWER(batch_no) LIKE ? OR LOWER(code_masked) LIKE ? OR LOWER(order_no) LIKE ? OR LOWER(channel_tag) LIKE ? OR LOWER(redeemed_guest_email) LIKE ?)",
			like, like, like, like, like,
		)
	}

	var stats redemptioncontract.VoucherStats
	if err := base.Session(&gorm.Session{}).Select(
		"COUNT(*) AS total_count, "+
			"COALESCE(SUM(CASE WHEN status = ? AND (expires_at IS NULL OR expires_at > ?) THEN 1 ELSE 0 END), 0) AS unused_count, "+
			"COALESCE(SUM(CASE WHEN status = ? THEN 1 ELSE 0 END), 0) AS locked_count, "+
			"COALESCE(SUM(CASE WHEN status = ? THEN 1 ELSE 0 END), 0) AS redeemed_count, "+
			"COALESCE(SUM(CASE WHEN status = ? THEN 1 ELSE 0 END), 0) AS voided_count, "+
			"COALESCE(SUM(CASE WHEN status = ? AND expires_at IS NOT NULL AND expires_at <= ? THEN 1 ELSE 0 END), 0) AS expired_count",
		redemptiondomain.VoucherStatusUnused, utcNow,
		redemptiondomain.VoucherStatusLocked,
		redemptiondomain.VoucherStatusRedeemed,
		redemptiondomain.VoucherStatusVoided,
		redemptiondomain.VoucherStatusUnused, utcNow,
	).Scan(&stats).Error; err != nil {
		return nil, 0, redemptioncontract.VoucherStats{}, err
	}

	filtered := base.Session(&gorm.Session{})
	switch strings.ToLower(strings.TrimSpace(filter.Status)) {
	case redemptiondomain.VoucherStatusUnused:
		filtered = filtered.Where("status = ? AND (expires_at IS NULL OR expires_at > ?)", redemptiondomain.VoucherStatusUnused, utcNow)
	case redemptiondomain.VoucherStatusExpired:
		filtered = filtered.Where("status = ? AND expires_at IS NOT NULL AND expires_at <= ?", redemptiondomain.VoucherStatusUnused, utcNow)
	case redemptiondomain.VoucherStatusLocked, redemptiondomain.VoucherStatusRedeemed, redemptiondomain.VoucherStatusVoided:
		filtered = filtered.Where("status = ?", strings.ToLower(strings.TrimSpace(filter.Status)))
	}

	var total int64
	if err := filtered.Session(&gorm.Session{}).Count(&total).Error; err != nil {
		return nil, 0, redemptioncontract.VoucherStats{}, err
	}

	var rows []redemptiondomain.RedemptionVoucher
	dataQuery := gormutil.ApplyPagination(filtered.Session(&gorm.Session{}), filter.Page, filter.PageSize)
	if err := dataQuery.Order("id DESC").Find(&rows).Error; err != nil {
		return nil, 0, redemptioncontract.VoucherStats{}, err
	}
	return rows, total, stats, nil
}

// ListBatches 分页查询制卡批次及各批次核销进度统计。
func (s *Store) ListBatches(filter redemptioncontract.BatchListFilter, now time.Time) ([]redemptiondomain.RedemptionBatch, int64, map[uint]redemptioncontract.VoucherStats, error) {
	utcNow := now.UTC()
	query := s.db.Model(&redemptiondomain.RedemptionBatch{}).Where("deleted_at IS NULL")
	if batchNo := strings.TrimSpace(filter.BatchNo); batchNo != "" {
		query = query.Where("batch_no = ?", batchNo)
	}
	if filter.ProductID > 0 {
		query = query.Where("product_id = ?", filter.ProductID)
	}
	if filter.SKUID > 0 {
		query = query.Where("sku_id = ?", filter.SKUID)
	}
	if tag := strings.TrimSpace(filter.ChannelTag); tag != "" {
		query = query.Where("channel_tag = ?", tag)
	}
	if env := strings.ToLower(strings.TrimSpace(filter.PaymentEnvironment)); env != "" {
		query = query.Where("payment_environment = ?", env)
	}
	if kw := strings.ToLower(strings.TrimSpace(filter.Keyword)); kw != "" {
		like := "%" + kw + "%"
		query = query.Where("(LOWER(batch_no) LIKE ? OR LOWER(name) LIKE ? OR LOWER(channel_tag) LIKE ? OR LOWER(note) LIKE ?)", like, like, like, like)
	}

	var total int64
	if err := query.Session(&gorm.Session{}).Count(&total).Error; err != nil {
		return nil, 0, nil, err
	}

	var batches []redemptiondomain.RedemptionBatch
	dataQuery := gormutil.ApplyPagination(query.Session(&gorm.Session{}), filter.Page, filter.PageSize)
	if err := dataQuery.Order("id DESC").Find(&batches).Error; err != nil {
		return nil, 0, nil, err
	}

	statsMap := make(map[uint]redemptioncontract.VoucherStats, len(batches))
	if len(batches) == 0 {
		return batches, total, statsMap, nil
	}
	batchIDs := make([]uint, 0, len(batches))
	for _, b := range batches {
		batchIDs = append(batchIDs, b.ID)
	}

	type batchStatRow struct {
		BatchID       uint  `gorm:"column:batch_id"`
		TotalCount    int64 `gorm:"column:total_count"`
		UnusedCount   int64 `gorm:"column:unused_count"`
		LockedCount   int64 `gorm:"column:locked_count"`
		RedeemedCount int64 `gorm:"column:redeemed_count"`
		VoidedCount   int64 `gorm:"column:voided_count"`
		ExpiredCount  int64 `gorm:"column:expired_count"`
	}
	var statRows []batchStatRow
	if err := s.db.Model(&redemptiondomain.RedemptionVoucher{}).
		Select(
			"batch_id, "+
				"COUNT(*) AS total_count, "+
				"COALESCE(SUM(CASE WHEN status = ? AND (expires_at IS NULL OR expires_at > ?) THEN 1 ELSE 0 END), 0) AS unused_count, "+
				"COALESCE(SUM(CASE WHEN status = ? THEN 1 ELSE 0 END), 0) AS locked_count, "+
				"COALESCE(SUM(CASE WHEN status = ? THEN 1 ELSE 0 END), 0) AS redeemed_count, "+
				"COALESCE(SUM(CASE WHEN status = ? THEN 1 ELSE 0 END), 0) AS voided_count, "+
				"COALESCE(SUM(CASE WHEN status = ? AND expires_at IS NOT NULL AND expires_at <= ? THEN 1 ELSE 0 END), 0) AS expired_count",
			redemptiondomain.VoucherStatusUnused, utcNow,
			redemptiondomain.VoucherStatusLocked,
			redemptiondomain.VoucherStatusRedeemed,
			redemptiondomain.VoucherStatusVoided,
			redemptiondomain.VoucherStatusUnused, utcNow,
		).
		Where("batch_id IN ? AND deleted_at IS NULL", batchIDs).
		Group("batch_id").
		Scan(&statRows).Error; err != nil {
		return nil, 0, nil, err
	}
	for _, r := range statRows {
		statsMap[r.BatchID] = redemptioncontract.VoucherStats{
			TotalCount:    r.TotalCount,
			UnusedCount:   r.UnusedCount,
			LockedCount:   r.LockedCount,
			RedeemedCount: r.RedeemedCount,
			VoidedCount:   r.VoidedCount,
			ExpiredCount:  r.ExpiredCount,
		}
	}
	return batches, total, statsMap, nil
}

// VoidVoucher 单张原子作废：仅允许 unused 状态转为 voided。
func (s *Store) VoidVoucher(id uint, reason string, now time.Time) (bool, error) {
	if id == 0 {
		return false, nil
	}
	utcNow := now.UTC()
	res := s.db.Model(&redemptiondomain.RedemptionVoucher{}).
		Where("id = ? AND status = ? AND deleted_at IS NULL", id, redemptiondomain.VoucherStatusUnused).
		Updates(map[string]interface{}{
			"status":      redemptiondomain.VoucherStatusVoided,
			"voided_at":   utcNow,
			"void_reason": strings.TrimSpace(reason),
			"updated_at":  utcNow,
		})
	return res.RowsAffected == 1, res.Error
}

// VoidBatch 按批次号批量作废该批次下所有剩余 unused 卡密。
func (s *Store) VoidBatch(batchNo, reason string, now time.Time) (int64, error) {
	trimmed := strings.TrimSpace(batchNo)
	if trimmed == "" {
		return 0, nil
	}
	utcNow := now.UTC()
	res := s.db.Model(&redemptiondomain.RedemptionVoucher{}).
		Where("batch_no = ? AND status = ? AND deleted_at IS NULL", trimmed, redemptiondomain.VoucherStatusUnused).
		Updates(map[string]interface{}{
			"status":      redemptiondomain.VoucherStatusVoided,
			"voided_at":   utcNow,
			"void_reason": strings.TrimSpace(reason),
			"updated_at":  utcNow,
		})
	return res.RowsAffected, res.Error
}

// ClaimUnusedForRedeem 原子 CAS 抢锁并直接核销（杜绝 SQLite 与 PostgreSQL 并发双花）。
func (s *Store) ClaimUnusedForRedeem(params redemptioncontract.ClaimRedeemParams) (bool, error) {
	utcNow := params.Now.UTC()
	updates := map[string]interface{}{
		"status":               redemptiondomain.VoucherStatusRedeemed,
		"redeemed_at":          utcNow,
		"redeemed_user_id":     params.UserID,
		"redeemed_guest_email": strings.TrimSpace(params.GuestEmail),
		"updated_at":           utcNow,
	}
	if params.IdempotencyKey != nil && strings.TrimSpace(*params.IdempotencyKey) != "" {
		key := strings.TrimSpace(*params.IdempotencyKey)
		updates["redeem_idempotency_key"] = &key
	}
	res := s.db.Model(&redemptiondomain.RedemptionVoucher{}).
		Where("code_hash = ? AND status = ? AND (expires_at IS NULL OR expires_at > ?) AND deleted_at IS NULL",
			params.CodeHash, redemptiondomain.VoucherStatusUnused, utcNow).
		Updates(updates)
	return res.RowsAffected == 1, res.Error
}

// AttachOrder 回写核销卡密绑定的本地订单 ID 与订单号。
func (s *Store) AttachOrder(voucherID, orderID uint, orderNo string, now time.Time) error {
	utcNow := now.UTC()
	oid := orderID
	res := s.db.Model(&redemptiondomain.RedemptionVoucher{}).
		Where("id = ? AND deleted_at IS NULL", voucherID).
		Updates(map[string]interface{}{
			"order_id":   &oid,
			"order_no":   strings.TrimSpace(orderNo),
			"updated_at": utcNow,
		})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected != 1 {
		return redemptioncontract.ErrConflict
	}
	return nil
}

// LockUnused 为需外部稀缺预留的商品执行第一阶段原子 CAS 抢锁（unused -> locked）。
func (s *Store) LockUnused(params redemptioncontract.LockVoucherParams) (bool, error) {
	utcNow := params.Now.UTC()
	updates := map[string]interface{}{
		"status":               redemptiondomain.VoucherStatusLocked,
		"locked_at":            utcNow,
		"lock_token":           strings.TrimSpace(params.LockToken),
		"redeemed_user_id":     params.UserID,
		"redeemed_guest_email": strings.TrimSpace(params.GuestEmail),
		"updated_at":           utcNow,
	}
	if params.IdempotencyKey != nil && strings.TrimSpace(*params.IdempotencyKey) != "" {
		key := strings.TrimSpace(*params.IdempotencyKey)
		updates["redeem_idempotency_key"] = &key
	}
	res := s.db.Model(&redemptiondomain.RedemptionVoucher{}).
		Where("code_hash = ? AND status = ? AND (expires_at IS NULL OR expires_at > ?) AND deleted_at IS NULL",
			params.CodeHash, redemptiondomain.VoucherStatusUnused, utcNow).
		Updates(updates)
	return res.RowsAffected == 1, res.Error
}

// FinalizeLocked 将已锁定的卡密原子推进至 redeemed 并绑定订单。
func (s *Store) FinalizeLocked(params redemptioncontract.FinalizeLockedParams) (bool, error) {
	utcNow := params.Now.UTC()
	oid := params.OrderID
	res := s.db.Model(&redemptiondomain.RedemptionVoucher{}).
		Where("id = ? AND status = ? AND lock_token = ? AND deleted_at IS NULL",
			params.VoucherID, redemptiondomain.VoucherStatusLocked, strings.TrimSpace(params.LockToken)).
		Updates(map[string]interface{}{
			"status":      redemptiondomain.VoucherStatusRedeemed,
			"redeemed_at": utcNow,
			"order_id":    &oid,
			"order_no":    strings.TrimSpace(params.OrderNo),
			"lock_token":  "",
			"updated_at":  utcNow,
		})
	return res.RowsAffected == 1, res.Error
}

// ReleaseLocked 在外部稀缺预留失败时按精确 lock_token 释放回 unused。
func (s *Store) ReleaseLocked(voucherID uint, lockToken string, now time.Time) (bool, error) {
	utcNow := now.UTC()
	res := s.db.Model(&redemptiondomain.RedemptionVoucher{}).
		Where("id = ? AND status = ? AND lock_token = ? AND deleted_at IS NULL",
			voucherID, redemptiondomain.VoucherStatusLocked, strings.TrimSpace(lockToken)).
		Updates(map[string]interface{}{
			"status":                 redemptiondomain.VoucherStatusUnused,
			"locked_at":              nil,
			"lock_token":             "",
			"redeemed_user_id":       nil,
			"redeemed_guest_email":   "",
			"redeem_idempotency_key": nil,
			"order_id":               nil,
			"order_no":               "",
			"updated_at":             utcNow,
		})
	return res.RowsAffected == 1, res.Error
}

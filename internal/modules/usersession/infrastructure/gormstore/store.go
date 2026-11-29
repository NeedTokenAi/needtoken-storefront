package gormstore

import (
	"errors"
	"strings"
	"time"

	"github.com/dujiao-next/internal/modules/usersession/contract"
	"github.com/dujiao-next/internal/modules/usersession/domain"
	"gorm.io/gorm"
)

type Store struct {
	db *gorm.DB
}

func New(db *gorm.DB) *Store {
	return &Store{db: db}
}

var _ contract.Store = (*Store)(nil)

func (s *Store) GetDevice(userID uint, deviceID string) (*domain.UserDevice, error) {
	if s == nil || s.db == nil || userID == 0 || strings.TrimSpace(deviceID) == "" {
		return nil, nil
	}
	var dev domain.UserDevice
	err := s.db.Where("user_id = ? AND device_id = ?", userID, deviceID).First(&dev).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &dev, nil
}

func (s *Store) UpsertDevice(device *domain.UserDevice) error {
	if s == nil || s.db == nil || device == nil {
		return nil
	}
	existing, err := s.GetDevice(device.UserID, device.DeviceID)
	if err != nil {
		return err
	}
	if existing == nil {
		return s.db.Create(device).Error
	}
	updates := map[string]any{
		"device_name":   device.DeviceName,
		"user_agent":    device.UserAgent,
		"last_ip":       device.LastIP,
		"last_location": device.LastLocation,
		"last_event":    device.LastEvent,
		"last_seen_at":  device.LastSeenAt,
		"updated_at":    device.UpdatedAt,
	}
	return s.db.Model(&domain.UserDevice{}).
		Where("id = ?", existing.ID).
		Updates(updates).Error
}

func (s *Store) ListDevicesByUser(userID uint) ([]domain.UserDevice, error) {
	if s == nil || s.db == nil || userID == 0 {
		return []domain.UserDevice{}, nil
	}
	var rows []domain.UserDevice
	err := s.db.Where("user_id = ?", userID).Order("last_seen_at DESC, id DESC").Find(&rows).Error
	return rows, err
}

func (s *Store) ListDevicesByUserIDs(userIDs []uint) ([]domain.UserDevice, error) {
	if s == nil || s.db == nil || len(userIDs) == 0 {
		return []domain.UserDevice{}, nil
	}
	var rows []domain.UserDevice
	err := s.db.Where("user_id IN ?", userIDs).Find(&rows).Error
	return rows, err
}

func (s *Store) CreateSession(sess *domain.UserDeviceSession) error {
	return s.db.Create(sess).Error
}

func (s *Store) GetSessionBySessionID(sessionID string) (*domain.UserDeviceSession, error) {
	if s == nil || s.db == nil || strings.TrimSpace(sessionID) == "" {
		return nil, nil
	}
	var row domain.UserDeviceSession
	err := s.db.Where("session_id = ?", sessionID).First(&row).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &row, nil
}

func (s *Store) ListSessionsByUser(userID uint, limit int) ([]domain.UserDeviceSession, error) {
	if s == nil || s.db == nil || userID == 0 {
		return []domain.UserDeviceSession{}, nil
	}
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	var rows []domain.UserDeviceSession
	err := s.db.Where("user_id = ?", userID).Order("last_seen_at DESC, id DESC").Limit(limit).Find(&rows).Error
	return rows, err
}

func (s *Store) ListActiveSessionsByUserIDs(userIDs []uint, activeAfter time.Time, now time.Time) ([]domain.UserDeviceSession, error) {
	if s == nil || s.db == nil || len(userIDs) == 0 {
		return []domain.UserDeviceSession{}, nil
	}
	var rows []domain.UserDeviceSession
	err := s.db.Where(
		"user_id IN ? AND status = ? AND expires_at > ? AND last_seen_at >= ?",
		userIDs, domain.SessionStatusActive, now, activeAfter,
	).Find(&rows).Error
	return rows, err
}

func (s *Store) UpdateSessionHeartbeat(sessionID string, lastSeen time.Time, addSeconds int64, clientIP, location, event string) error {
	updates := map[string]any{
		"last_seen_at": lastSeen,
		"updated_at":   lastSeen,
	}
	if addSeconds > 0 {
		updates["online_seconds"] = gorm.Expr("online_seconds + ?", addSeconds)
	}
	if strings.TrimSpace(clientIP) != "" {
		updates["client_ip"] = strings.TrimSpace(clientIP)
	}
	if strings.TrimSpace(location) != "" {
		updates["location"] = strings.TrimSpace(location)
	}
	if strings.TrimSpace(event) != "" {
		updates["last_event"] = strings.TrimSpace(event)
	}
	return s.db.Model(&domain.UserDeviceSession{}).
		Where("session_id = ? AND status = ?", sessionID, domain.SessionStatusActive).
		Updates(updates).Error
}

func (s *Store) AddDeviceOnlineSeconds(userID uint, deviceID string, lastSeen time.Time, addSeconds int64, clientIP, location, event string) error {
	updates := map[string]any{
		"last_seen_at": lastSeen,
		"updated_at":   lastSeen,
	}
	if addSeconds > 0 {
		updates["total_online_seconds"] = gorm.Expr("total_online_seconds + ?", addSeconds)
	}
	if strings.TrimSpace(clientIP) != "" {
		updates["last_ip"] = strings.TrimSpace(clientIP)
	}
	if strings.TrimSpace(location) != "" {
		updates["last_location"] = strings.TrimSpace(location)
	}
	if strings.TrimSpace(event) != "" {
		updates["last_event"] = strings.TrimSpace(event)
	}
	return s.db.Model(&domain.UserDevice{}).
		Where("user_id = ? AND device_id = ?", userID, deviceID).
		Updates(updates).Error
}

func (s *Store) UpdateSessionExpiry(sessionID string, expiresAt time.Time, allowedMinutes int, lastEvent string, now time.Time) error {
	updates := map[string]any{
		"expires_at":      expiresAt,
		"allowed_minutes": allowedMinutes,
		"updated_at":      now,
	}
	if strings.TrimSpace(lastEvent) != "" {
		updates["last_event"] = strings.TrimSpace(lastEvent)
	}
	return s.db.Model(&domain.UserDeviceSession{}).
		Where("session_id = ? AND status = ?", sessionID, domain.SessionStatusActive).
		Updates(updates).Error
}

func (s *Store) RevokeSession(sessionID, reason string, now time.Time) (bool, error) {
	res := s.db.Model(&domain.UserDeviceSession{}).
		Where("session_id = ? AND status = ?", sessionID, domain.SessionStatusActive).
		Updates(map[string]any{
			"status":        domain.SessionStatusRevoked,
			"revoke_reason": reason,
			"last_event":    "会话已下线",
			"updated_at":    now,
		})
	return res.RowsAffected > 0, res.Error
}

func (s *Store) RevokeDeviceSessions(userID uint, deviceID, excludeSessionID, reason string, now time.Time) ([]string, error) {
	_ = s.db.Model(&domain.UserDeviceSession{}).
		Where("user_id = ? AND status = ? AND expires_at <= ?", userID, domain.SessionStatusActive, now).
		Update("status", domain.SessionStatusExpired).Error

	q := s.db.Model(&domain.UserDeviceSession{}).
		Where("user_id = ? AND device_id = ? AND status = ? AND expires_at > ?", userID, deviceID, domain.SessionStatusActive, now)
	if strings.TrimSpace(excludeSessionID) != "" {
		q = q.Where("session_id <> ?", excludeSessionID)
	}
	var ids []string
	if err := q.Pluck("session_id", &ids).Error; err != nil {
		return nil, err
	}
	if len(ids) == 0 {
		return nil, nil
	}
	err := s.db.Model(&domain.UserDeviceSession{}).
		Where("session_id IN ?", ids).
		Updates(map[string]any{
			"status":        domain.SessionStatusRevoked,
			"revoke_reason": reason,
			"last_event":    "设备已被移出在线",
			"updated_at":    now,
		}).Error
	return ids, err
}

func (s *Store) RevokeOtherUserSessions(userID uint, keepSessionID, reason string, now time.Time) ([]string, error) {
	_ = s.db.Model(&domain.UserDeviceSession{}).
		Where("user_id = ? AND status = ? AND expires_at <= ?", userID, domain.SessionStatusActive, now).
		Update("status", domain.SessionStatusExpired).Error

	q := s.db.Model(&domain.UserDeviceSession{}).
		Where("user_id = ? AND status = ? AND expires_at > ?", userID, domain.SessionStatusActive, now)
	if strings.TrimSpace(keepSessionID) != "" {
		q = q.Where("session_id <> ?", keepSessionID)
	}
	var ids []string
	if err := q.Pluck("session_id", &ids).Error; err != nil {
		return nil, err
	}
	if len(ids) == 0 {
		return nil, nil
	}
	err := s.db.Model(&domain.UserDeviceSession{}).
		Where("session_id IN ?", ids).
		Updates(map[string]any{
			"status":        domain.SessionStatusRevoked,
			"revoke_reason": reason,
			"last_event":    "已被其他终端踢下线",
			"updated_at":    now,
		}).Error
	return ids, err
}

func (s *Store) RevokeAllUserSessions(userID uint, reason string, now time.Time) ([]string, error) {
	return s.RevokeOtherUserSessions(userID, "", reason, now)
}

func (s *Store) SetDeviceBlocked(userID uint, deviceID string, blocked bool, reason string, now time.Time) error {
	var blockedAt *time.Time
	event := "解除设备拉黑"
	if blocked {
		t := now
		blockedAt = &t
		event = "设备已被拉黑"
	} else {
		reason = ""
	}
	res := s.db.Model(&domain.UserDevice{}).
		Where("user_id = ? AND device_id = ?", userID, deviceID).
		Updates(map[string]any{
			"is_blocked":     blocked,
			"blocked_at":     blockedAt,
			"blocked_reason": reason,
			"last_event":     event,
			"updated_at":     now,
		})
	return res.Error
}

func (s *Store) CreateLoginNotice(notice *domain.UserLoginNotice) error {
	return s.db.Create(notice).Error
}

func (s *Store) GetLoginNotice(userID uint, noticeID string) (*domain.UserLoginNotice, error) {
	var row domain.UserLoginNotice
	err := s.db.Where("user_id = ? AND notice_id = ?", userID, noticeID).First(&row).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &row, nil
}

func (s *Store) ListPendingLoginNotices(userID uint, excludeSessionID string, since time.Time) ([]domain.UserLoginNotice, error) {
	q := s.db.Where("user_id = ? AND status = ? AND created_at >= ?", userID, domain.NoticeStatusPending, since)
	if strings.TrimSpace(excludeSessionID) != "" {
		q = q.Where("target_session_id <> ?", excludeSessionID)
	}
	var rows []domain.UserLoginNotice
	err := q.Order("created_at DESC").Limit(10).Find(&rows).Error
	return rows, err
}

func (s *Store) ResolveLoginNotice(noticeID, status string, allowedMinutes int, resolvedAt time.Time) error {
	return s.db.Model(&domain.UserLoginNotice{}).
		Where("notice_id = ?", noticeID).
		Updates(map[string]any{
			"status":          status,
			"allowed_minutes": allowedMinutes,
			"resolved_at":     &resolvedAt,
		}).Error
}

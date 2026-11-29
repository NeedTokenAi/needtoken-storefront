package contract

import (
	"context"
	"time"

	"github.com/dujiao-next/internal/modules/usersession/domain"
)

type DeviceView struct {
	DeviceID             string     `json:"device_id"`
	DeviceName           string     `json:"device_name"`
	Online               bool       `json:"online"`
	IsCurrent            bool       `json:"is_current"`
	IsBlocked            bool       `json:"is_blocked"`
	BlockedAt            *time.Time `json:"blocked_at,omitempty"`
	BlockedReason        string     `json:"blocked_reason,omitempty"`
	LastIP               string     `json:"last_ip"`
	LastLocation         string     `json:"last_location,omitempty"`
	LastEvent            string     `json:"last_event"`
	FirstSeenAt          time.Time  `json:"first_seen_at"`
	LastSeenAt           time.Time  `json:"last_seen_at"`
	CurrentSessionID     string     `json:"current_session_id,omitempty"`
	SessionStartedAt     *time.Time `json:"session_started_at,omitempty"`
	SessionExpiresAt     *time.Time `json:"session_expires_at,omitempty"`
	AllowedMinutes       int        `json:"allowed_minutes,omitempty"`
	CurrentOnlineSeconds int64      `json:"current_online_seconds"`
	TotalOnlineSeconds   int64      `json:"total_online_seconds"`
	ActiveSessionCount   int        `json:"active_session_count"`
}

type AccessEventView struct {
	SessionID     string    `json:"session_id"`
	DeviceID      string    `json:"device_id"`
	DeviceName    string    `json:"device_name"`
	ClientIP      string    `json:"client_ip"`
	Location      string    `json:"location,omitempty"`
	LoginSource   string    `json:"login_source"`
	Status        string    `json:"status"`
	LastEvent     string    `json:"last_event"`
	OnlineSeconds int64     `json:"online_seconds"`
	CreatedAt     time.Time `json:"created_at"`
	LastSeenAt    time.Time `json:"last_seen_at"`
	ExpiresAt     time.Time `json:"expires_at"`
}

type LoginNoticeView struct {
	NoticeID        string    `json:"notice_id"`
	TargetSessionID string    `json:"target_session_id"`
	TargetDeviceID  string    `json:"target_device_id"`
	DeviceName      string    `json:"device_name"`
	ClientIP        string    `json:"client_ip"`
	Location        string    `json:"location,omitempty"`
	Status          string    `json:"status"`
	AllowedMinutes  int       `json:"allowed_minutes,omitempty"`
	CreatedAt       time.Time `json:"created_at"`
}

type DevicesOverview struct {
	CurrentIP      string            `json:"current_ip"`
	CurrentDevice  string            `json:"current_device_id,omitempty"`
	OnlineCount    int               `json:"online_count"`
	TotalCount     int               `json:"total_count"`
	BlockedCount   int               `json:"blocked_count"`
	Devices        []DeviceView      `json:"devices"`
	RecentEvents   []AccessEventView `json:"recent_events"`
	PendingNotices []LoginNoticeView `json:"pending_notices"`
}

type UserDeviceStat struct {
	UserID       uint `json:"user_id"`
	OnlineCount  int  `json:"online_count"`
	TotalCount   int  `json:"total_count"`
	BlockedCount int  `json:"blocked_count"`
}

type OpenSessionInput struct {
	UserID         uint
	RawDeviceToken string
	ClientIP       string
	Location       string
	UserAgent      string
	LoginSource    string
	Event          string
	ExpiresAt      time.Time
}

type OpenSessionResult struct {
	SessionID string
	DeviceID  string
	Notice    *LoginNoticeView
}

type SessionEvent struct {
	Type      string           `json:"type"` // "login_notice" | "session_revoked" | "session_updated"
	SessionID string           `json:"session_id,omitempty"`
	DeviceID  string           `json:"device_id,omitempty"`
	Reason    string           `json:"reason,omitempty"`
	ExpiresAt *time.Time       `json:"expires_at,omitempty"`
	Notice    *LoginNoticeView `json:"notice,omitempty"`
}

type AuthRequestMeta struct {
	RawDeviceToken string
	ClientIP       string
	Location       string
	UserAgent      string
}

type authRequestMetaKey struct{}

func WithAuthRequestMeta(ctx context.Context, meta AuthRequestMeta) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, authRequestMetaKey{}, meta)
}

func AuthRequestMetaFromContext(ctx context.Context) (AuthRequestMeta, bool) {
	if ctx == nil {
		return AuthRequestMeta{}, false
	}
	v, ok := ctx.Value(authRequestMetaKey{}).(AuthRequestMeta)
	return v, ok
}

// SessionValidator 供 HTTP 鉴权中间件校验受管单设备会话状态。
type SessionValidator interface {
	ValidateAccessSession(ctx context.Context, userID uint, sessionID string) bool
}

// Store 封装设备与会话持久化能力。
type Store interface {
	GetDevice(userID uint, deviceID string) (*domain.UserDevice, error)
	UpsertDevice(device *domain.UserDevice) error
	ListDevicesByUser(userID uint) ([]domain.UserDevice, error)
	ListDevicesByUserIDs(userIDs []uint) ([]domain.UserDevice, error)

	CreateSession(sess *domain.UserDeviceSession) error
	GetSessionBySessionID(sessionID string) (*domain.UserDeviceSession, error)
	ListSessionsByUser(userID uint, limit int) ([]domain.UserDeviceSession, error)
	ListActiveSessionsByUserIDs(userIDs []uint, activeAfter time.Time, now time.Time) ([]domain.UserDeviceSession, error)
	UpdateSessionHeartbeat(sessionID string, lastSeen time.Time, addSeconds int64, clientIP, location, event string) error
	AddDeviceOnlineSeconds(userID uint, deviceID string, lastSeen time.Time, addSeconds int64, clientIP, location, event string) error
	UpdateSessionExpiry(sessionID string, expiresAt time.Time, allowedMinutes int, lastEvent string, now time.Time) error
	RevokeSession(sessionID, reason string, now time.Time) (bool, error)
	RevokeDeviceSessions(userID uint, deviceID, excludeSessionID, reason string, now time.Time) ([]string, error)
	RevokeOtherUserSessions(userID uint, keepSessionID, reason string, now time.Time) ([]string, error)
	RevokeAllUserSessions(userID uint, reason string, now time.Time) ([]string, error)
	SetDeviceBlocked(userID uint, deviceID string, blocked bool, reason string, now time.Time) error

	CreateLoginNotice(notice *domain.UserLoginNotice) error
	GetLoginNotice(userID uint, noticeID string) (*domain.UserLoginNotice, error)
	ListPendingLoginNotices(userID uint, excludeSessionID string, since time.Time) ([]domain.UserLoginNotice, error)
	ResolveLoginNotice(noticeID, status string, allowedMinutes int, resolvedAt time.Time) error
}

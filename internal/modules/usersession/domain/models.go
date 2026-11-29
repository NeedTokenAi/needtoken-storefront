package domain

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
	"time"
)

const (
	SessionStatusActive  = "active"
	SessionStatusRevoked = "revoked"
	SessionStatusExpired = "expired"

	NoticeStatusPending  = "pending"
	NoticeStatusAllowed  = "allowed"
	NoticeStatusRejected = "rejected"
	NoticeStatusBlocked  = "blocked"

	DecisionAllow  = "allow"
	DecisionReject = "reject"
	DecisionBlock  = "block"

	OnlineActiveWindow = 10 * time.Minute
	MaxHeartbeatDelta  = 5 * time.Minute
	MaxAllowedMinutes  = 30 * 24 * 60 // 最长显式授权 30 天
)

var (
	ErrDeviceBlocked            = fmt.Errorf("device is blocked")
	ErrSessionNotFound          = fmt.Errorf("session not found")
	ErrNoticeNotFound           = fmt.Errorf("login notice not found")
	ErrInvalidDecision          = fmt.Errorf("invalid login notice decision")
	ErrCannotKickCurrentDevice  = fmt.Errorf("cannot kick current device")
	ErrCannotBlockCurrentDevice = fmt.Errorf("cannot block current device")
)

// UserDeviceSession 表示单次登录建立的服务端可管控会话。
type UserDeviceSession struct {
	ID             uint      `gorm:"primarykey" json:"id"`
	SessionID      string    `gorm:"type:varchar(64);uniqueIndex;not null" json:"session_id"`
	UserID         uint      `gorm:"index;not null" json:"user_id"`
	DeviceID       string    `gorm:"type:varchar(64);index;not null" json:"device_id"`
	DeviceName     string    `gorm:"type:varchar(128)" json:"device_name"`
	UserAgent      string    `gorm:"type:varchar(255)" json:"-"`
	ClientIP       string    `gorm:"type:varchar(64)" json:"client_ip"`
	Location       string    `gorm:"type:varchar(128)" json:"location"`
	LoginSource    string    `gorm:"type:varchar(32)" json:"login_source"`
	Status         string    `gorm:"type:varchar(32);index;not null" json:"status"`
	RevokeReason   string    `gorm:"type:varchar(64)" json:"revoke_reason,omitempty"`
	LastEvent      string    `gorm:"type:varchar(128)" json:"last_event"`
	OnlineSeconds  int64     `gorm:"not null;default:0" json:"online_seconds"`
	AllowedMinutes int       `gorm:"not null;default:0" json:"allowed_minutes"`
	LastSeenAt     time.Time `gorm:"index;not null" json:"last_seen_at"`
	ExpiresAt      time.Time `gorm:"index;not null" json:"expires_at"`
	CreatedAt      time.Time `gorm:"index;not null" json:"created_at"`
	UpdatedAt      time.Time `gorm:"not null" json:"updated_at"`
}

func (UserDeviceSession) TableName() string {
	return "user_device_sessions"
}

// UserDevice 聚合用户名下某台物理/浏览器设备的累计时长、最近访问事件与黑名单状态。
type UserDevice struct {
	ID                 uint       `gorm:"primarykey" json:"id"`
	UserID             uint       `gorm:"uniqueIndex:idx_user_devices_uid_did;not null" json:"user_id"`
	DeviceID           string     `gorm:"type:varchar(64);uniqueIndex:idx_user_devices_uid_did;not null" json:"device_id"`
	DeviceName         string     `gorm:"type:varchar(128)" json:"device_name"`
	UserAgent          string     `gorm:"type:varchar(255)" json:"-"`
	LastIP             string     `gorm:"type:varchar(64)" json:"last_ip"`
	LastLocation       string     `gorm:"type:varchar(128)" json:"last_location"`
	LastEvent          string     `gorm:"type:varchar(128)" json:"last_event"`
	TotalOnlineSeconds int64      `gorm:"not null;default:0" json:"total_online_seconds"`
	FirstSeenAt        time.Time  `gorm:"not null" json:"first_seen_at"`
	LastSeenAt         time.Time  `gorm:"index;not null" json:"last_seen_at"`
	IsBlocked          bool       `gorm:"not null" json:"is_blocked"`
	BlockedAt          *time.Time `json:"blocked_at,omitempty"`
	BlockedReason      string     `gorm:"type:varchar(128)" json:"blocked_reason,omitempty"`
	CreatedAt          time.Time  `json:"created_at"`
	UpdatedAt          time.Time  `json:"updated_at"`
}

func (UserDevice) TableName() string {
	return "user_devices"
}

// UserLoginNotice 记录新设备 B 登录成功时向已在线设备 A 发出的实时管控提示单。
type UserLoginNotice struct {
	ID              uint       `gorm:"primarykey" json:"id"`
	NoticeID        string     `gorm:"type:varchar(64);uniqueIndex;not null" json:"notice_id"`
	UserID          uint       `gorm:"index;not null" json:"user_id"`
	TargetSessionID string     `gorm:"type:varchar(64);index;not null" json:"target_session_id"`
	TargetDeviceID  string     `gorm:"type:varchar(64);not null" json:"target_device_id"`
	DeviceName      string     `gorm:"type:varchar(128)" json:"device_name"`
	ClientIP        string     `gorm:"type:varchar(64)" json:"client_ip"`
	Location        string     `gorm:"type:varchar(128)" json:"location"`
	Status          string     `gorm:"type:varchar(32);index;not null" json:"status"`
	AllowedMinutes  int        `gorm:"not null;default:0" json:"allowed_minutes"`
	CreatedAt       time.Time  `gorm:"index;not null" json:"created_at"`
	ResolvedAt      *time.Time `json:"resolved_at,omitempty"`
}

func (UserLoginNotice) TableName() string {
	return "user_login_notices"
}

func GenerateOpaqueID(prefix string) (string, error) {
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	if prefix == "" {
		return hex.EncodeToString(buf), nil
	}
	return prefix + "_" + hex.EncodeToString(buf), nil
}

// DeriveDeviceID 生成与用户及原始设备 Cookie/UA 绑定的不可逆公开设备 ID。
func DeriveDeviceID(secret, rawDeviceToken, userAgent string, userID uint) string {
	key := strings.TrimSpace(secret)
	if key == "" {
		key = "needtoken-device-id-v1"
	}
	mac := hmac.New(sha256.New, []byte(key))
	seed := strings.TrimSpace(rawDeviceToken)
	if seed != "" {
		mac.Write([]byte(fmt.Sprintf("uid:%d|tok:%s", userID, seed)))
	} else {
		mac.Write([]byte(fmt.Sprintf("uid:%d|ua:%s", userID, ParseDeviceName(userAgent))))
	}
	sum := hex.EncodeToString(mac.Sum(nil))
	return "dev_" + sum[:24]
}

// ParseDeviceName 从 User-Agent 提取可读的操作系统与浏览器名称。
func ParseDeviceName(userAgent string) string {
	ua := strings.TrimSpace(userAgent)
	if ua == "" {
		return "未知设备"
	}
	lower := strings.ToLower(ua)

	osName := "桌面设备"
	switch {
	case strings.Contains(lower, "iphone"):
		osName = "iPhone"
	case strings.Contains(lower, "ipad"):
		osName = "iPad"
	case strings.Contains(lower, "android"):
		osName = "Android"
	case strings.Contains(lower, "mac os x") || strings.Contains(lower, "macintosh"):
		osName = "macOS"
	case strings.Contains(lower, "windows"):
		osName = "Windows"
	case strings.Contains(lower, "linux"):
		osName = "Linux"
	}

	browser := "浏览器"
	switch {
	case strings.Contains(lower, "telegram"):
		browser = "Telegram"
	case strings.Contains(lower, "edg/"):
		browser = "Edge"
	case strings.Contains(lower, "opr/") || strings.Contains(lower, "opera"):
		browser = "Opera"
	case strings.Contains(lower, "firefox/"):
		browser = "Firefox"
	case strings.Contains(lower, "chrome/") || strings.Contains(lower, "crios/"):
		browser = "Chrome"
	case strings.Contains(lower, "safari/"):
		browser = "Safari"
	case strings.Contains(lower, "curl/"):
		browser = "CLI"
	}
	return osName + " · " + browser
}

func FormatLocation(country, city, clientIP string) string {
	c := strings.TrimSpace(country)
	ct := strings.TrimSpace(city)
	ip := strings.TrimSpace(clientIP)
	if ip == "127.0.0.1" || ip == "::1" || strings.HasPrefix(ip, "192.168.") || strings.HasPrefix(ip, "10.") {
		if c == "" && ct == "" {
			return "本地网络"
		}
	}
	if c != "" && ct != "" && !strings.EqualFold(c, ct) {
		return c + " · " + ct
	}
	if ct != "" {
		return ct
	}
	if c != "" {
		return c
	}
	return ""
}

package application

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/dujiao-next/internal/modules/usersession/contract"
	"github.com/dujiao-next/internal/modules/usersession/domain"
)

const (
	sessionStateCacheTTL  = 5 * time.Second
	pendingNoticeLookback = 30 * time.Minute
)

type Options struct {
	Store  contract.Store
	Secret string
	Clock  func() time.Time
}

type cachedSessionState struct {
	userID      uint
	deviceID    string
	valid       bool
	expiresAt   time.Time
	cachedUntil time.Time
}

type sseSubscriber struct {
	id        uint64
	userID    uint
	sessionID string
	ch        chan contract.SessionEvent
}

type Service struct {
	store  contract.Store
	secret string
	clock  func() time.Time

	cacheMu sync.RWMutex
	cache   map[string]cachedSessionState

	subMu   sync.RWMutex
	nextSub uint64
	subs    map[uint]map[uint64]*sseSubscriber
}

func NewService(opts Options) *Service {
	clk := opts.Clock
	if clk == nil {
		clk = time.Now
	}
	return &Service{
		store:  opts.Store,
		secret: opts.Secret,
		clock:  clk,
		cache:  make(map[string]cachedSessionState),
		subs:   make(map[uint]map[uint64]*sseSubscriber),
	}
}

var _ contract.SessionValidator = (*Service)(nil)

func (s *Service) now() time.Time {
	return s.clock().UTC()
}

func (s *Service) DeriveDeviceID(userID uint, rawDeviceToken, userAgent string) string {
	return domain.DeriveDeviceID(s.secret, rawDeviceToken, userAgent, userID)
}

func (s *Service) CheckDeviceAllowed(userID uint, rawDeviceToken, userAgent string) (string, error) {
	if s == nil || s.store == nil || userID == 0 {
		return "", nil
	}
	deviceID := s.DeriveDeviceID(userID, rawDeviceToken, userAgent)
	dev, err := s.store.GetDevice(userID, deviceID)
	if err != nil {
		return "", err
	}
	if dev != nil && dev.IsBlocked {
		return deviceID, domain.ErrDeviceBlocked
	}
	return deviceID, nil
}

func (s *Service) invalidateSessionCache(sessionIDs ...string) {
	if s == nil || len(sessionIDs) == 0 {
		return
	}
	s.cacheMu.Lock()
	for _, id := range sessionIDs {
		if trimmed := strings.TrimSpace(id); trimmed != "" {
			delete(s.cache, trimmed)
		}
	}
	s.cacheMu.Unlock()
}

func (s *Service) ValidateAccessSession(_ context.Context, userID uint, sessionID string) bool {
	if s == nil || s.store == nil {
		return true
	}
	sid := strings.TrimSpace(sessionID)
	if sid == "" {
		// 兼容升级前尚未携带 sid 的存量访问令牌
		return true
	}
	now := s.now()

	s.cacheMu.RLock()
	cached, hit := s.cache[sid]
	s.cacheMu.RUnlock()
	if hit && now.Before(cached.cachedUntil) {
		return cached.valid && cached.userID == userID && now.Before(cached.expiresAt)
	}

	sess, err := s.store.GetSessionBySessionID(sid)
	if err != nil || sess == nil || sess.UserID != userID {
		s.storeCachedState(sid, cachedSessionState{valid: false, cachedUntil: now.Add(sessionStateCacheTTL)})
		return false
	}
	valid := sess.Status == domain.SessionStatusActive && now.Before(sess.ExpiresAt)
	if valid {
		if dev, dErr := s.store.GetDevice(userID, sess.DeviceID); dErr == nil && dev != nil && dev.IsBlocked {
			valid = false
		}
	}
	s.storeCachedState(sid, cachedSessionState{
		userID:      sess.UserID,
		deviceID:    sess.DeviceID,
		valid:       valid,
		expiresAt:   sess.ExpiresAt,
		cachedUntil: now.Add(sessionStateCacheTTL),
	})
	return valid
}

func (s *Service) storeCachedState(sid string, st cachedSessionState) {
	s.cacheMu.Lock()
	if len(s.cache) > 8192 {
		now := s.now()
		for k, v := range s.cache {
			if !now.Before(v.cachedUntil) {
				delete(s.cache, k)
			}
		}
	}
	s.cache[sid] = st
	s.cacheMu.Unlock()
}

func (s *Service) OpenSession(_ context.Context, input contract.OpenSessionInput) (*contract.OpenSessionResult, error) {
	if s == nil || s.store == nil || input.UserID == 0 {
		return &contract.OpenSessionResult{}, nil
	}
	deviceID, err := s.CheckDeviceAllowed(input.UserID, input.RawDeviceToken, input.UserAgent)
	if err != nil {
		return nil, err
	}

	now := s.now()
	activeBeforeOpen, _ := s.store.ListActiveSessionsByUserIDs([]uint{input.UserID}, now.Add(-domain.OnlineActiveWindow), now)
	hasOtherOnlineDevice := false
	for i := range activeBeforeOpen {
		if activeBeforeOpen[i].DeviceID != deviceID {
			hasOtherOnlineDevice = true
			break
		}
	}

	sessionID, err := domain.GenerateOpaqueID("sid")
	if err != nil {
		return nil, err
	}
	deviceName := domain.ParseDeviceName(input.UserAgent)
	uaTrimmed := strings.TrimSpace(input.UserAgent)
	if len(uaTrimmed) > 250 {
		uaTrimmed = uaTrimmed[:250]
	}
	eventDesc := strings.TrimSpace(input.Event)
	if eventDesc == "" {
		eventDesc = "账号登录成功"
	}
	expiresAt := input.ExpiresAt
	if expiresAt.IsZero() || !expiresAt.After(now) {
		expiresAt = now.Add(24 * time.Hour)
	}

	devRecord := &domain.UserDevice{
		UserID:       input.UserID,
		DeviceID:     deviceID,
		DeviceName:   deviceName,
		UserAgent:    uaTrimmed,
		LastIP:       strings.TrimSpace(input.ClientIP),
		LastLocation: strings.TrimSpace(input.Location),
		LastEvent:    eventDesc,
		FirstSeenAt:  now,
		LastSeenAt:   now,
		IsBlocked:    false,
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	if err := s.store.UpsertDevice(devRecord); err != nil {
		return nil, err
	}

	sessRecord := &domain.UserDeviceSession{
		SessionID:   sessionID,
		UserID:      input.UserID,
		DeviceID:    deviceID,
		DeviceName:  deviceName,
		UserAgent:   uaTrimmed,
		ClientIP:    strings.TrimSpace(input.ClientIP),
		Location:    strings.TrimSpace(input.Location),
		LoginSource: strings.TrimSpace(input.LoginSource),
		Status:      domain.SessionStatusActive,
		LastEvent:   eventDesc,
		LastSeenAt:  now,
		ExpiresAt:   expiresAt,
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	if err := s.store.CreateSession(sessRecord); err != nil {
		return nil, err
	}

	s.storeCachedState(sessionID, cachedSessionState{
		userID:      input.UserID,
		deviceID:    deviceID,
		valid:       true,
		expiresAt:   expiresAt,
		cachedUntil: now.Add(sessionStateCacheTTL),
	})

	out := &contract.OpenSessionResult{
		SessionID: sessionID,
		DeviceID:  deviceID,
	}

	if hasOtherOnlineDevice {
		noticeID, nErr := domain.GenerateOpaqueID("lnt")
		if nErr == nil {
			notice := &domain.UserLoginNotice{
				NoticeID:        noticeID,
				UserID:          input.UserID,
				TargetSessionID: sessionID,
				TargetDeviceID:  deviceID,
				DeviceName:      deviceName,
				ClientIP:        sessRecord.ClientIP,
				Location:        sessRecord.Location,
				Status:          domain.NoticeStatusPending,
				CreatedAt:       now,
			}
			if cErr := s.store.CreateLoginNotice(notice); cErr == nil {
				view := toNoticeView(*notice)
				out.Notice = &view
				s.publishToOtherSessions(input.UserID, sessionID, contract.SessionEvent{
					Type:   "login_notice",
					Notice: &view,
				})
			}
		}
	}
	return out, nil
}

func toNoticeView(n domain.UserLoginNotice) contract.LoginNoticeView {
	return contract.LoginNoticeView{
		NoticeID:        n.NoticeID,
		TargetSessionID: n.TargetSessionID,
		TargetDeviceID:  n.TargetDeviceID,
		DeviceName:      n.DeviceName,
		ClientIP:        n.ClientIP,
		Location:        n.Location,
		Status:          n.Status,
		AllowedMinutes:  n.AllowedMinutes,
		CreatedAt:       n.CreatedAt,
	}
}

func (s *Service) Heartbeat(_ context.Context, userID uint, sessionID, rawDeviceToken, clientIP, location, userAgent, event string) ([]contract.LoginNoticeView, error) {
	if s == nil || s.store == nil || userID == 0 {
		return []contract.LoginNoticeView{}, nil
	}
	now := s.now()
	sid := strings.TrimSpace(sessionID)
	deviceID := s.DeriveDeviceID(userID, rawDeviceToken, userAgent)

	if sid != "" {
		sess, err := s.store.GetSessionBySessionID(sid)
		if err != nil {
			return nil, err
		}
		if sess == nil || sess.UserID != userID || sess.Status != domain.SessionStatusActive || !now.Before(sess.ExpiresAt) {
			return nil, domain.ErrSessionNotFound
		}
		deviceID = sess.DeviceID
		if dev, _ := s.store.GetDevice(userID, deviceID); dev != nil && dev.IsBlocked {
			return nil, domain.ErrDeviceBlocked
		}

		var deltaSec int64
		if gap := now.Sub(sess.LastSeenAt); gap > 0 {
			if gap > domain.MaxHeartbeatDelta {
				gap = domain.MaxHeartbeatDelta
			}
			deltaSec = int64(gap.Seconds())
		}
		_ = s.store.UpdateSessionHeartbeat(sid, now, deltaSec, clientIP, location, event)
		_ = s.store.AddDeviceOnlineSeconds(userID, deviceID, now, deltaSec, clientIP, location, event)
	} else {
		// 存量无 sid 老令牌平滑注册设备信息
		dev, _ := s.store.GetDevice(userID, deviceID)
		if dev != nil && dev.IsBlocked {
			return nil, domain.ErrDeviceBlocked
		}
		if dev == nil {
			_ = s.store.UpsertDevice(&domain.UserDevice{
				UserID:       userID,
				DeviceID:     deviceID,
				DeviceName:   domain.ParseDeviceName(userAgent),
				UserAgent:    strings.TrimSpace(userAgent),
				LastIP:       strings.TrimSpace(clientIP),
				LastLocation: strings.TrimSpace(location),
				LastEvent:    "会话在线活跃",
				FirstSeenAt:  now,
				LastSeenAt:   now,
				CreatedAt:    now,
				UpdatedAt:    now,
			})
		} else {
			var deltaSec int64
			if gap := now.Sub(dev.LastSeenAt); gap > 0 && gap <= domain.MaxHeartbeatDelta {
				deltaSec = int64(gap.Seconds())
			}
			_ = s.store.AddDeviceOnlineSeconds(userID, deviceID, now, deltaSec, clientIP, location, event)
		}
	}

	pending, err := s.store.ListPendingLoginNotices(userID, sid, now.Add(-pendingNoticeLookback))
	if err != nil {
		return []contract.LoginNoticeView{}, nil
	}
	views := make([]contract.LoginNoticeView, 0, len(pending))
	for i := range pending {
		if pending[i].TargetDeviceID == deviceID {
			continue
		}
		views = append(views, toNoticeView(pending[i]))
	}
	return views, nil
}

func (s *Service) DecideLoginNotice(_ context.Context, userID uint, actorSessionID, noticeID, action string, durationMinutes int) (*contract.LoginNoticeView, error) {
	if s == nil || s.store == nil || userID == 0 {
		return nil, domain.ErrNoticeNotFound
	}
	notice, err := s.store.GetLoginNotice(userID, strings.TrimSpace(noticeID))
	if err != nil {
		return nil, err
	}
	if notice == nil || (actorSessionID != "" && notice.TargetSessionID == actorSessionID) {
		return nil, domain.ErrNoticeNotFound
	}
	now := s.now()
	act := strings.ToLower(strings.TrimSpace(action))

	switch act {
	case domain.DecisionAllow:
		if durationMinutes <= 0 {
			durationMinutes = 720 // 默认允许 12 小时
		}
		if durationMinutes > domain.MaxAllowedMinutes {
			durationMinutes = domain.MaxAllowedMinutes
		}
		expiresAt := now.Add(time.Duration(durationMinutes) * time.Minute)
		eventDesc := fmt.Sprintf("已由在线设备授权允许 %d 分钟", durationMinutes)
		if err := s.store.UpdateSessionExpiry(notice.TargetSessionID, expiresAt, durationMinutes, eventDesc, now); err != nil {
			return nil, err
		}
		if err := s.store.ResolveLoginNotice(notice.NoticeID, domain.NoticeStatusAllowed, durationMinutes, now); err != nil {
			return nil, err
		}
		s.invalidateSessionCache(notice.TargetSessionID)
		s.publishToSessions(userID, []string{notice.TargetSessionID}, contract.SessionEvent{
			Type:      "session_updated",
			SessionID: notice.TargetSessionID,
			ExpiresAt: &expiresAt,
		})
		notice.Status = domain.NoticeStatusAllowed
		notice.AllowedMinutes = durationMinutes

	case domain.DecisionReject:
		_, _ = s.store.RevokeSession(notice.TargetSessionID, "rejected_by_online_device", now)
		if err := s.store.ResolveLoginNotice(notice.NoticeID, domain.NoticeStatusRejected, 0, now); err != nil {
			return nil, err
		}
		s.invalidateSessionCache(notice.TargetSessionID)
		s.publishToSessions(userID, []string{notice.TargetSessionID}, contract.SessionEvent{
			Type:      "session_revoked",
			SessionID: notice.TargetSessionID,
			Reason:    "rejected_by_online_device",
		})
		notice.Status = domain.NoticeStatusRejected

	case domain.DecisionBlock:
		if err := s.store.SetDeviceBlocked(userID, notice.TargetDeviceID, true, "异地登录安全提示中拉黑", now); err != nil {
			return nil, err
		}
		revokedIDs, _ := s.store.RevokeDeviceSessions(userID, notice.TargetDeviceID, actorSessionID, "device_blocked", now)
		if !slices.Contains(revokedIDs, notice.TargetSessionID) {
			_, _ = s.store.RevokeSession(notice.TargetSessionID, "device_blocked", now)
			revokedIDs = append(revokedIDs, notice.TargetSessionID)
		}
		if err := s.store.ResolveLoginNotice(notice.NoticeID, domain.NoticeStatusBlocked, 0, now); err != nil {
			return nil, err
		}
		s.invalidateSessionCache(revokedIDs...)
		s.publishToSessions(userID, revokedIDs, contract.SessionEvent{
			Type:     "session_revoked",
			DeviceID: notice.TargetDeviceID,
			Reason:   "device_blocked",
		})
		notice.Status = domain.NoticeStatusBlocked

	default:
		return nil, domain.ErrInvalidDecision
	}

	view := toNoticeView(*notice)
	return &view, nil
}

func (s *Service) GetOverview(_ context.Context, userID uint, currentSessionID, currentDeviceID, currentIP string) (*contract.DevicesOverview, error) {
	if s == nil || s.store == nil || userID == 0 {
		return &contract.DevicesOverview{
			CurrentIP:      currentIP,
			Devices:        []contract.DeviceView{},
			RecentEvents:   []contract.AccessEventView{},
			PendingNotices: []contract.LoginNoticeView{},
		}, nil
	}
	now := s.now()
	activeCutoff := now.Add(-domain.OnlineActiveWindow)

	devices, err := s.store.ListDevicesByUser(userID)
	if err != nil {
		return nil, err
	}
	sessions, err := s.store.ListSessionsByUser(userID, 50)
	if err != nil {
		return nil, err
	}

	if currentSessionID != "" && currentDeviceID == "" {
		for i := range sessions {
			if sessions[i].SessionID == currentSessionID {
				currentDeviceID = sessions[i].DeviceID
				break
			}
		}
	}

	type activeAgg struct {
		count         int
		latestSession *domain.UserDeviceSession
		onlineSeconds int64
	}
	byDevice := make(map[string]*activeAgg)
	events := make([]contract.AccessEventView, 0, len(sessions))

	for i := range sessions {
		sess := sessions[i]
		status := sess.Status
		if status == domain.SessionStatusActive && !now.Before(sess.ExpiresAt) {
			status = domain.SessionStatusExpired
		}
		isOnline := status == domain.SessionStatusActive && !sess.LastSeenAt.Before(activeCutoff)
		if sess.SessionID == currentSessionID && status == domain.SessionStatusActive {
			isOnline = true
		}
		if isOnline {
			agg := byDevice[sess.DeviceID]
			if agg == nil {
				agg = &activeAgg{}
				byDevice[sess.DeviceID] = agg
			}
			agg.count++
			agg.onlineSeconds += max(sess.OnlineSeconds, int64(now.Sub(sess.CreatedAt).Seconds()))
			if agg.latestSession == nil || sess.LastSeenAt.After(agg.latestSession.LastSeenAt) {
				cp := sess
				agg.latestSession = &cp
			}
		}
		events = append(events, contract.AccessEventView{
			SessionID:     sess.SessionID,
			DeviceID:      sess.DeviceID,
			DeviceName:    sess.DeviceName,
			ClientIP:      sess.ClientIP,
			Location:      sess.Location,
			LoginSource:   sess.LoginSource,
			Status:        status,
			LastEvent:     sess.LastEvent,
			OnlineSeconds: sess.OnlineSeconds,
			CreatedAt:     sess.CreatedAt,
			LastSeenAt:    sess.LastSeenAt,
			ExpiresAt:     sess.ExpiresAt,
		})
	}

	deviceViews := make([]contract.DeviceView, 0, len(devices))
	onlineCount := 0
	blockedCount := 0
	for i := range devices {
		dev := devices[i]
		agg := byDevice[dev.DeviceID]
		isCurrent := currentDeviceID != "" && dev.DeviceID == currentDeviceID
		online := !dev.IsBlocked && agg != nil && agg.count > 0
		if online {
			onlineCount++
		}
		if dev.IsBlocked {
			blockedCount++
		}
		view := contract.DeviceView{
			DeviceID:           dev.DeviceID,
			DeviceName:         dev.DeviceName,
			Online:             online,
			IsCurrent:          isCurrent,
			IsBlocked:          dev.IsBlocked,
			BlockedAt:          dev.BlockedAt,
			BlockedReason:      dev.BlockedReason,
			LastIP:             dev.LastIP,
			LastLocation:       dev.LastLocation,
			LastEvent:          dev.LastEvent,
			FirstSeenAt:        dev.FirstSeenAt,
			LastSeenAt:         dev.LastSeenAt,
			TotalOnlineSeconds: dev.TotalOnlineSeconds,
		}
		if agg != nil && agg.latestSession != nil {
			view.ActiveSessionCount = agg.count
			view.CurrentSessionID = agg.latestSession.SessionID
			started := agg.latestSession.CreatedAt
			expires := agg.latestSession.ExpiresAt
			view.SessionStartedAt = &started
			view.SessionExpiresAt = &expires
			view.AllowedMinutes = agg.latestSession.AllowedMinutes
			liveSec := int64(now.Sub(started).Seconds())
			if liveSec < agg.latestSession.OnlineSeconds {
				liveSec = agg.latestSession.OnlineSeconds
			}
			view.CurrentOnlineSeconds = max(int64(0), liveSec)
			if view.TotalOnlineSeconds < view.CurrentOnlineSeconds {
				view.TotalOnlineSeconds = view.CurrentOnlineSeconds
			}
		}
		deviceViews = append(deviceViews, view)
	}

	// 将当前设备与在线设备优先置顶展示
	slices.SortStableFunc(deviceViews, func(a, b contract.DeviceView) int {
		if a.IsCurrent != b.IsCurrent {
			if a.IsCurrent {
				return -1
			}
			return 1
		}
		if a.Online != b.Online {
			if a.Online {
				return -1
			}
			return 1
		}
		return b.LastSeenAt.Compare(a.LastSeenAt)
	})

	pendingRows, _ := s.store.ListPendingLoginNotices(userID, currentSessionID, now.Add(-pendingNoticeLookback))
	pendingViews := make([]contract.LoginNoticeView, 0, len(pendingRows))
	for i := range pendingRows {
		if currentDeviceID != "" && pendingRows[i].TargetDeviceID == currentDeviceID {
			continue
		}
		pendingViews = append(pendingViews, toNoticeView(pendingRows[i]))
	}

	return &contract.DevicesOverview{
		CurrentIP:      currentIP,
		CurrentDevice:  currentDeviceID,
		OnlineCount:    onlineCount,
		TotalCount:     len(deviceViews),
		BlockedCount:   blockedCount,
		Devices:        deviceViews,
		RecentEvents:   events,
		PendingNotices: pendingViews,
	}, nil
}

func (s *Service) KickDevice(_ context.Context, userID uint, targetDeviceID, currentDeviceID, currentSessionID, reason string, allowSelf bool) (int, error) {
	if s == nil || s.store == nil || userID == 0 {
		return 0, nil
	}
	target := strings.TrimSpace(targetDeviceID)
	if target == "" {
		return 0, domain.ErrSessionNotFound
	}
	if !allowSelf && currentDeviceID != "" && target == currentDeviceID {
		return 0, domain.ErrCannotKickCurrentDevice
	}
	excludeSID := currentSessionID
	if allowSelf {
		excludeSID = ""
	}
	if strings.TrimSpace(reason) == "" {
		reason = "kicked_by_user"
	}
	revokedIDs, err := s.store.RevokeDeviceSessions(userID, target, excludeSID, reason, s.now())
	if err != nil {
		return 0, err
	}
	s.invalidateSessionCache(revokedIDs...)
	s.publishToSessions(userID, revokedIDs, contract.SessionEvent{
		Type:     "session_revoked",
		DeviceID: target,
		Reason:   reason,
	})
	return len(revokedIDs), nil
}

func (s *Service) KickOtherDevices(_ context.Context, userID uint, keepSessionID, reason string) (int, error) {
	if s == nil || s.store == nil || userID == 0 {
		return 0, nil
	}
	if strings.TrimSpace(reason) == "" {
		reason = "kicked_other_devices"
	}
	revokedIDs, err := s.store.RevokeOtherUserSessions(userID, keepSessionID, reason, s.now())
	if err != nil {
		return 0, err
	}
	s.invalidateSessionCache(revokedIDs...)
	s.publishToSessions(userID, revokedIDs, contract.SessionEvent{
		Type:   "session_revoked",
		Reason: reason,
	})
	return len(revokedIDs), nil
}

func (s *Service) RevokeSingleSession(_ context.Context, userID uint, sessionID, reason string) error {
	if s == nil || s.store == nil || strings.TrimSpace(sessionID) == "" {
		return nil
	}
	_, err := s.store.RevokeSession(sessionID, reason, s.now())
	s.invalidateSessionCache(sessionID)
	if userID > 0 {
		s.publishToSessions(userID, []string{sessionID}, contract.SessionEvent{
			Type:      "session_revoked",
			SessionID: sessionID,
			Reason:    reason,
		})
	}
	return err
}

func (s *Service) BlockDevice(_ context.Context, userID uint, targetDeviceID, currentDeviceID, currentSessionID, reason string, allowSelf bool) error {
	if s == nil || s.store == nil || userID == 0 {
		return nil
	}
	target := strings.TrimSpace(targetDeviceID)
	if target == "" {
		return domain.ErrSessionNotFound
	}
	if !allowSelf && currentDeviceID != "" && target == currentDeviceID {
		return domain.ErrCannotBlockCurrentDevice
	}
	if strings.TrimSpace(reason) == "" {
		reason = "手动拉黑设备"
	}
	now := s.now()
	if err := s.store.SetDeviceBlocked(userID, target, true, reason, now); err != nil {
		return err
	}
	excludeSID := currentSessionID
	if allowSelf {
		excludeSID = ""
	}
	revokedIDs, _ := s.store.RevokeDeviceSessions(userID, target, excludeSID, "device_blocked", now)
	s.invalidateSessionCache(revokedIDs...)
	s.publishToSessions(userID, revokedIDs, contract.SessionEvent{
		Type:     "session_revoked",
		DeviceID: target,
		Reason:   "device_blocked",
	})
	return nil
}

func (s *Service) UnblockDevice(_ context.Context, userID uint, targetDeviceID string) error {
	if s == nil || s.store == nil || userID == 0 {
		return nil
	}
	target := strings.TrimSpace(targetDeviceID)
	if target == "" {
		return domain.ErrSessionNotFound
	}
	return s.store.SetDeviceBlocked(userID, target, false, "", s.now())
}

func (s *Service) BatchUserDeviceStats(userIDs []uint) (map[uint]contract.UserDeviceStat, error) {
	out := make(map[uint]contract.UserDeviceStat, len(userIDs))
	if s == nil || s.store == nil || len(userIDs) == 0 {
		return out, nil
	}
	now := s.now()
	devices, err := s.store.ListDevicesByUserIDs(userIDs)
	if err != nil {
		return nil, err
	}
	activeSessions, err := s.store.ListActiveSessionsByUserIDs(userIDs, now.Add(-domain.OnlineActiveWindow), now)
	if err != nil {
		return nil, err
	}

	blockedSet := make(map[string]bool)
	for i := range devices {
		dev := devices[i]
		st := out[dev.UserID]
		st.UserID = dev.UserID
		st.TotalCount++
		if dev.IsBlocked {
			st.BlockedCount++
			blockedSet[fmt.Sprintf("%d:%s", dev.UserID, dev.DeviceID)] = true
		}
		out[dev.UserID] = st
	}

	seenOnlineDevice := make(map[string]bool)
	for i := range activeSessions {
		sess := activeSessions[i]
		key := fmt.Sprintf("%d:%s", sess.UserID, sess.DeviceID)
		if blockedSet[key] || seenOnlineDevice[key] {
			continue
		}
		seenOnlineDevice[key] = true
		st := out[sess.UserID]
		st.UserID = sess.UserID
		st.OnlineCount++
		out[sess.UserID] = st
	}
	return out, nil
}

func (s *Service) Subscribe(userID uint, sessionID string) (<-chan contract.SessionEvent, func()) {
	ch := make(chan contract.SessionEvent, 8)
	if s == nil || userID == 0 {
		close(ch)
		return ch, func() {}
	}
	s.subMu.Lock()
	s.nextSub++
	subID := s.nextSub
	bucket := s.subs[userID]
	if bucket == nil {
		bucket = make(map[uint64]*sseSubscriber)
		s.subs[userID] = bucket
	}
	bucket[subID] = &sseSubscriber{
		id:        subID,
		userID:    userID,
		sessionID: strings.TrimSpace(sessionID),
		ch:        ch,
	}
	s.subMu.Unlock()

	unsubscribe := func() {
		s.subMu.Lock()
		if b := s.subs[userID]; b != nil {
			delete(b, subID)
			if len(b) == 0 {
				delete(s.subs, userID)
			}
		}
		s.subMu.Unlock()
	}
	return ch, unsubscribe
}

func (s *Service) publishToOtherSessions(userID uint, excludeSessionID string, ev contract.SessionEvent) {
	s.subMu.RLock()
	defer s.subMu.RUnlock()
	bucket := s.subs[userID]
	for _, sub := range bucket {
		if excludeSessionID != "" && sub.sessionID == excludeSessionID {
			continue
		}
		select {
		case sub.ch <- ev:
		default:
		}
	}
}

func (s *Service) publishToSessions(userID uint, sessionIDs []string, ev contract.SessionEvent) {
	if len(sessionIDs) == 0 {
		return
	}
	s.subMu.RLock()
	defer s.subMu.RUnlock()
	bucket := s.subs[userID]
	for _, sub := range bucket {
		if sub.sessionID == "" || slices.Contains(sessionIDs, sub.sessionID) {
			select {
			case sub.ch <- ev:
			default:
			}
		}
	}
}

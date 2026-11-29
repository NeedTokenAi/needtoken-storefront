package application_test

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/dujiao-next/internal/modules/usersession/application"
	"github.com/dujiao-next/internal/modules/usersession/contract"
	"github.com/dujiao-next/internal/modules/usersession/domain"
	"github.com/dujiao-next/internal/modules/usersession/infrastructure/gormstore"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestUserSessionAlertsDurationKickAndBlacklist(t *testing.T) {
	runCase := func(t *testing.T, db *gorm.DB) {
		t.Helper()
		// Run AutoMigrate twice to verify schema idempotency.
		require.NoError(t, db.AutoMigrate(&domain.UserDeviceSession{}, &domain.UserDevice{}, &domain.UserLoginNotice{}))
		require.NoError(t, db.AutoMigrate(&domain.UserDeviceSession{}, &domain.UserDevice{}, &domain.UserLoginNotice{}))

		now := time.Date(2026, 11, 29, 9, 0, 0, 0, time.UTC)
		svc := application.NewService(application.Options{
			Store:  gormstore.New(db),
			Secret: "test-session-secret-0123456789",
			Clock:  func() time.Time { return now },
		})
		ctx := context.Background()
		const userID = uint(42)

		// 1. 设备 A 首次登录：不产生异地登录通知。
		openA, err := svc.OpenSession(ctx, contract.OpenSessionInput{
			UserID:         userID,
			RawDeviceToken: "tok_device_a_0000000000000000",
			ClientIP:       "203.0.113.1",
			Location:       "SG · Singapore",
			UserAgent:      "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) Chrome/130.0.0.0",
			LoginSource:    "web",
			Event:          "账号密码登录",
			ExpiresAt:      now.Add(24 * time.Hour),
		})
		require.NoError(t, err)
		require.NotEmpty(t, openA.SessionID)
		assert.Nil(t, openA.Notice)
		assert.True(t, svc.ValidateAccessSession(ctx, userID, openA.SessionID))

		// 订阅设备 A 的实时事件流。
		eventsA, unsubA := svc.Subscribe(userID, openA.SessionID)
		defer unsubA()

		// 推进 2 分钟并执行设备 A 心跳，验证登录时长累加。
		now = now.Add(2 * time.Minute)
		pendingA, err := svc.Heartbeat(ctx, userID, openA.SessionID, "tok_device_a_0000000000000000", "203.0.113.1", "SG · Singapore", "Macintosh Chrome/130", "访问控制台")
		require.NoError(t, err)
		assert.Empty(t, pendingA)

		// 2. 新设备 B 登录成功：A 实时收到 login_notice，且心跳也可拉取待处理通知。
		openB, err := svc.OpenSession(ctx, contract.OpenSessionInput{
			UserID:         userID,
			RawDeviceToken: "tok_device_b_1111111111111111",
			ClientIP:       "198.51.100.88",
			Location:       "JP · Tokyo",
			UserAgent:      "Mozilla/5.0 (Windows NT 10.0; Win64; x64) Edg/130.0.0.0",
			LoginSource:    "web",
			Event:          "账号密码登录",
			ExpiresAt:      now.Add(24 * time.Hour),
		})
		require.NoError(t, err)
		require.NotNil(t, openB.Notice)
		assert.Equal(t, "Windows · Edge", openB.Notice.DeviceName)

		select {
		case ev := <-eventsA:
			assert.Equal(t, "login_notice", ev.Type)
			require.NotNil(t, ev.Notice)
			assert.Equal(t, openB.Notice.NoticeID, ev.Notice.NoticeID)
		default:
			t.Fatal("expected real-time SSE login_notice on device A")
		}

		// 3. 设备 A 选择允许设备 B 在线 30 分钟：30 分钟内有效，第 31 分钟自动失效。
		decidedAllow, err := svc.DecideLoginNotice(ctx, userID, openA.SessionID, openB.Notice.NoticeID, domain.DecisionAllow, 30)
		require.NoError(t, err)
		assert.Equal(t, domain.NoticeStatusAllowed, decidedAllow.Status)
		assert.Equal(t, 30, decidedAllow.AllowedMinutes)
		assert.True(t, svc.ValidateAccessSession(ctx, userID, openB.SessionID))

		now = now.Add(31 * time.Minute)
		assert.False(t, svc.ValidateAccessSession(ctx, userID, openB.SessionID))

		// 保持设备 A 活跃。
		_, err = svc.Heartbeat(ctx, userID, openA.SessionID, "tok_device_a_0000000000000000", "203.0.113.1", "SG · Singapore", "Macintosh Chrome/130", "")
		require.NoError(t, err)

		// 4. 第三台设备 C 登录，设备 A 选择「拉黑设备」：C 立即被踢下线且后续无法再次登录。
		openC, err := svc.OpenSession(ctx, contract.OpenSessionInput{
			UserID:         userID,
			RawDeviceToken: "tok_device_c_2222222222222222",
			ClientIP:       "192.0.2.77",
			Location:       "US · Los Angeles",
			UserAgent:      "Mozilla/5.0 (X11; Linux x86_64) Firefox/131.0",
			LoginSource:    "web",
			ExpiresAt:      now.Add(24 * time.Hour),
		})
		require.NoError(t, err)
		require.NotNil(t, openC.Notice)

		_, err = svc.DecideLoginNotice(ctx, userID, openA.SessionID, openC.Notice.NoticeID, domain.DecisionBlock, 0)
		require.NoError(t, err)
		assert.False(t, svc.ValidateAccessSession(ctx, userID, openC.SessionID))

		// 被拉黑设备 C 尝试重登必须被拒绝。
		_, err = svc.OpenSession(ctx, contract.OpenSessionInput{
			UserID:         userID,
			RawDeviceToken: "tok_device_c_2222222222222222",
			ClientIP:       "192.0.2.77",
			UserAgent:      "Mozilla/5.0 (X11; Linux x86_64) Firefox/131.0",
			ExpiresAt:      now.Add(24 * time.Hour),
		})
		assert.ErrorIs(t, err, domain.ErrDeviceBlocked)

		// 5. 防护检查：不能踢出或拉黑当前正在操作的本机 A。
		_, err = svc.KickDevice(ctx, userID, openA.DeviceID, openA.DeviceID, openA.SessionID, "", false)
		assert.ErrorIs(t, err, domain.ErrCannotKickCurrentDevice)
		err = svc.BlockDevice(ctx, userID, openA.DeviceID, openA.DeviceID, openA.SessionID, "", false)
		assert.ErrorIs(t, err, domain.ErrCannotBlockCurrentDevice)

		// 解除拉黑后，设备 C 可恢复登录。
		require.NoError(t, svc.UnblockDevice(ctx, userID, openC.DeviceID))
		reopenC, err := svc.OpenSession(ctx, contract.OpenSessionInput{
			UserID:         userID,
			RawDeviceToken: "tok_device_c_2222222222222222",
			ClientIP:       "192.0.2.77",
			UserAgent:      "Mozilla/5.0 (X11; Linux x86_64) Firefox/131.0",
			ExpiresAt:      now.Add(24 * time.Hour),
		})
		require.NoError(t, err)
		assert.True(t, svc.ValidateAccessSession(ctx, userID, reopenC.SessionID))

		// 一键踢出其他设备后，C 掉线，本机 A 保持在线。
		kicked, err := svc.KickOtherDevices(ctx, userID, openA.SessionID, "manual_cleanup")
		require.NoError(t, err)
		assert.Equal(t, 1, kicked)
		assert.False(t, svc.ValidateAccessSession(ctx, userID, reopenC.SessionID))
		assert.True(t, svc.ValidateAccessSession(ctx, userID, openA.SessionID))
	}

	t.Run("sqlite", func(t *testing.T) {
		db, err := gorm.Open(sqlite.Open("file:usersession_svc_test?mode=memory&cache=shared"), &gorm.Config{})
		require.NoError(t, err)
		runCase(t, db)
	})

	t.Run("postgres", func(t *testing.T) {
		dsn := os.Getenv("TEST_POSTGRES_DSN")
		if dsn == "" {
			t.Skip("TEST_POSTGRES_DSN is not configured")
		}
		db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
		require.NoError(t, err)
		sqlDB, err := db.DB()
		require.NoError(t, err)
		_ = db.Migrator().DropTable(&domain.UserLoginNotice{}, &domain.UserDeviceSession{}, &domain.UserDevice{})
		t.Cleanup(func() {
			_ = db.Migrator().DropTable(&domain.UserLoginNotice{}, &domain.UserDeviceSession{}, &domain.UserDevice{})
			_ = sqlDB.Close()
		})
		runCase(t, db)
	})
}

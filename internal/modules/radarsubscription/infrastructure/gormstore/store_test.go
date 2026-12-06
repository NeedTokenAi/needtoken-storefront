package gormstore

import (
	"fmt"
	"strings"
	"testing"
	"time"

	radarsubscriptiondomain "github.com/dujiao-next/internal/modules/radarsubscription/domain"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestUpsertDeliverySQLiteInsertAndConflictIncrement(t *testing.T) {
	dsn := fmt.Sprintf("file:radar_delivery_%d?mode=memory&cache=shared", time.Now().UnixNano())
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&radarsubscriptiondomain.EventDelivery{}))

	store := New(db)

	require.NoError(t, store.UpsertDelivery(&radarsubscriptiondomain.EventDelivery{
		Channel:   radarsubscriptiondomain.ChannelCodex,
		RecordID:  "rec-100",
		UserID:    3,
		Email:     "member@example.com",
		Status:    radarsubscriptiondomain.DeliveryStatusFailed,
		Attempts:  1,
		LastError: "smtp temporary error",
	}))

	sent, err := store.HasSentDelivery(radarsubscriptiondomain.ChannelCodex, "rec-100", 3)
	require.NoError(t, err)
	assert.False(t, sent)

	rows, err := store.ListUserDeliveries(3, 10)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	assert.Equal(t, 1, rows[0].Attempts)
	assert.Equal(t, radarsubscriptiondomain.DeliveryStatusFailed, rows[0].Status)
	assert.Equal(t, "smtp temporary error", rows[0].LastError)

	sentAt := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	require.NoError(t, store.UpsertDelivery(&radarsubscriptiondomain.EventDelivery{
		Channel:  radarsubscriptiondomain.ChannelCodex,
		RecordID: "rec-100",
		UserID:   3,
		Email:    "member@example.com",
		Status:   radarsubscriptiondomain.DeliveryStatusSent,
		Attempts: 1,
		SentAt:   &sentAt,
	}))

	sent, err = store.HasSentDelivery(radarsubscriptiondomain.ChannelCodex, "rec-100", 3)
	require.NoError(t, err)
	assert.True(t, sent)

	rows, err = store.ListUserDeliveries(3, 10)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	assert.Equal(t, 2, rows[0].Attempts)
	assert.Equal(t, radarsubscriptiondomain.DeliveryStatusSent, rows[0].Status)
	assert.Empty(t, rows[0].LastError)
	require.NotNil(t, rows[0].SentAt)
	assert.True(t, rows[0].SentAt.Equal(sentAt))
}

type dryRunConnPool struct {
	gorm.ConnPool
}

func TestUpsertDeliveryPostgresSQLQualifiesAttemptsColumn(t *testing.T) {
	// Guard against PostgreSQL SQLSTATE 42702 (column reference "attempts" is ambiguous)
	// in ON CONFLICT DO UPDATE SET clauses where both target table and EXCLUDED expose attempts.
	db, err := gorm.Open(postgres.New(postgres.Config{
		Conn: dryRunConnPool{},
	}), &gorm.Config{
		DryRun:               true,
		DisableAutomaticPing: true,
	})
	require.NoError(t, err)

	sentAt := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	delivery := &radarsubscriptiondomain.EventDelivery{
		Channel:  radarsubscriptiondomain.ChannelGemini,
		RecordID: "rec-pg-1",
		UserID:   3,
		Email:    "member@example.com",
		Status:   radarsubscriptiondomain.DeliveryStatusSent,
		Attempts: 1,
		SentAt:   &sentAt,
	}

	var capturedSQL string
	err = db.Callback().Create().After("gorm:create").Register("test:capture_sql", func(tx *gorm.DB) {
		capturedSQL = tx.Statement.SQL.String()
	})
	require.NoError(t, err)

	store := New(db)
	require.NoError(t, store.UpsertDelivery(delivery))

	assert.Contains(t, capturedSQL, `ON CONFLICT ("channel","record_id","user_id") DO UPDATE SET`)
	assert.Contains(t, capturedSQL, `"attempts"=radar_event_deliveries.attempts + 1`)
	assert.False(t, strings.Contains(capturedSQL, `"attempts"=attempts + 1`), "unqualified attempts causes PostgreSQL 42702: %s", capturedSQL)
}

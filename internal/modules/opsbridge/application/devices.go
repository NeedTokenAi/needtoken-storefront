package application

import (
	"strings"

	opscontract "github.com/dujiao-next/internal/modules/opsbridge/contract"
	usersessioncontract "github.com/dujiao-next/internal/modules/usersession/contract"
)

func (s *Service) WithUserDevices(store opscontract.UserDeviceStore) *Service {
	s.userDevices = store
	return s
}

func (s *Service) ListUserDevices(userID uint) (*usersessioncontract.DevicesOverview, error) {
	if s.userDevices == nil {
		return nil, opscontract.ErrNotConfigured
	}
	if userID == 0 {
		return nil, opscontract.ErrInvalidInput
	}
	return s.userDevices.ListUserDevices(userID)
}

func (s *Service) KickUserDevice(userID uint, deviceID, reason string) (int, error) {
	if s.userDevices == nil {
		return 0, opscontract.ErrNotConfigured
	}
	if userID == 0 || strings.TrimSpace(deviceID) == "" {
		return 0, opscontract.ErrInvalidInput
	}
	return s.userDevices.KickUserDevice(userID, strings.TrimSpace(deviceID), strings.TrimSpace(reason))
}

func (s *Service) KickAllUserDevices(userID uint, reason string) (int, error) {
	if s.userDevices == nil {
		return 0, opscontract.ErrNotConfigured
	}
	if userID == 0 {
		return 0, opscontract.ErrInvalidInput
	}
	return s.userDevices.KickAllUserDevices(userID, strings.TrimSpace(reason))
}

func (s *Service) BlockUserDevice(userID uint, deviceID, reason string) error {
	if s.userDevices == nil {
		return opscontract.ErrNotConfigured
	}
	if userID == 0 || strings.TrimSpace(deviceID) == "" {
		return opscontract.ErrInvalidInput
	}
	return s.userDevices.BlockUserDevice(userID, strings.TrimSpace(deviceID), strings.TrimSpace(reason))
}

func (s *Service) UnblockUserDevice(userID uint, deviceID string) error {
	if s.userDevices == nil {
		return opscontract.ErrNotConfigured
	}
	if userID == 0 || strings.TrimSpace(deviceID) == "" {
		return opscontract.ErrInvalidInput
	}
	return s.userDevices.UnblockUserDevice(userID, strings.TrimSpace(deviceID))
}

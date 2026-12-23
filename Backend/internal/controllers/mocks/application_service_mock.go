package mocks

import (
	"Backend/internal/models"

	"github.com/stretchr/testify/mock"
)

type ApplicationServiceMock struct {
	mock.Mock
}

func (m *ApplicationServiceMock) Apply(userID, companyID, matchID uint) (*models.UserApplicationStatus, error) {
	args := m.Called(userID, companyID, matchID)
	if args.Get(0) == nil {
		return nil, args.Error(1)
	}
	return args.Get(0).(*models.UserApplicationStatus), args.Error(1)
}

func (m *ApplicationServiceMock) UpdateStatus(applicationID uint, userID uint, status string, notes *string, isAdmin bool) (*models.UserApplicationStatus, error) {
	args := m.Called(applicationID, userID, status, notes, isAdmin)
	if args.Get(0) == nil {
		return nil, args.Error(1)
	}
	return args.Get(0).(*models.UserApplicationStatus), args.Error(1)
}

func (m *ApplicationServiceMock) Withdraw(applicationID, userID uint, isAdmin bool) (*models.UserApplicationStatus, error) {
	args := m.Called(applicationID, userID, isAdmin)
	if args.Get(0) == nil {
		return nil, args.Error(1)
	}
	return args.Get(0).(*models.UserApplicationStatus), args.Error(1)
}

func (m *ApplicationServiceMock) Accept(applicationID, userID uint, isAdmin bool) (*models.UserApplicationStatus, error) {
	args := m.Called(applicationID, userID, isAdmin)
	if args.Get(0) == nil {
		return nil, args.Error(1)
	}
	return args.Get(0).(*models.UserApplicationStatus), args.Error(1)
}

func (m *ApplicationServiceMock) ListForAdmin(userID, companyID uint, status string, schoolID *uint, studentName string, limit, offset int) ([]*models.UserApplicationStatus, int64, error) {
	args := m.Called(userID, companyID, status, schoolID, studentName, limit, offset)
	if args.Get(0) == nil {
		return nil, 0, args.Error(2)
	}
	return args.Get(0).([]*models.UserApplicationStatus), args.Get(1).(int64), args.Error(2)
}

func (m *ApplicationServiceMock) ListForOwner(userID, companyID uint, status string, limit, offset int) ([]*models.UserApplicationStatus, int64, error) {
	args := m.Called(userID, companyID, status, limit, offset)
	if args.Get(0) == nil {
		return nil, 0, args.Error(2)
	}
	return args.Get(0).([]*models.UserApplicationStatus), args.Get(1).(int64), args.Error(2)
}

func (m *ApplicationServiceMock) UpdateStatusAsOwner(applicationID, userID uint, status string, notes *string) (*models.UserApplicationStatus, error) {
	args := m.Called(applicationID, userID, status, notes)
	if args.Get(0) == nil {
		return nil, args.Error(1)
	}
	return args.Get(0).(*models.UserApplicationStatus), args.Error(1)
}

func (m *ApplicationServiceMock) GetApplicationsByUser(userID uint) ([]*models.UserApplicationStatus, error) {
	args := m.Called(userID)
	if args.Get(0) == nil {
		return nil, args.Error(1)
	}
	return args.Get(0).([]*models.UserApplicationStatus), args.Error(1)
}

func (m *ApplicationServiceMock) GetCorrelation(userID, companyID uint) ([]map[string]any, error) {
	args := m.Called(userID, companyID)
	if args.Get(0) == nil {
		return nil, args.Error(1)
	}
	return args.Get(0).([]map[string]any), args.Error(1)
}

// OwnerSchoolID は応募の所有ユーザーの学校IDを返す(#1157)
func (m *ApplicationServiceMock) OwnerSchoolID(applicationID uint) (*uint, error) {
	args := m.Called(applicationID)
	if args.Get(0) == nil {
		return nil, args.Error(1)
	}
	return args.Get(0).(*uint), args.Error(1)
}

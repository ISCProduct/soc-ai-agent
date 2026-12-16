// Package integrationtest はテスト用のメモリ上の integration.Repository（SOCAIAGENT-857）。
// 本番のコードから import しないこと。
package integrationtest

import (
	"context"
	"slices"
	"time"

	"Backend/domain/repository"
	"Backend/internal/models"
)

// FakeRepo はメモリ上の integration.Repository。
type FakeRepo struct {
	Clients   map[string]*models.IntegrationClient
	Companies []models.Company
	nextID    uint
}

func NewFakeRepo() *FakeRepo { return &FakeRepo{Clients: map[string]*models.IntegrationClient{}} }

func (f *FakeRepo) Create(_ context.Context, c *models.IntegrationClient) error {
	f.nextID++
	c.ID = f.nextID
	cp := *c
	f.Clients[c.ClientID] = &cp
	return nil
}

func (f *FakeRepo) byID(id uint) *models.IntegrationClient {
	for _, c := range f.Clients {
		if c.ID == id {
			return c
		}
	}
	return nil
}

func (f *FakeRepo) FindByID(_ context.Context, id uint) (*models.IntegrationClient, error) {
	if c := f.byID(id); c != nil {
		cp := *c
		return &cp, nil
	}
	return nil, repository.ErrNotFound
}

func (f *FakeRepo) FindByClientID(_ context.Context, clientID string) (*models.IntegrationClient, error) {
	if c, ok := f.Clients[clientID]; ok {
		cp := *c
		return &cp, nil
	}
	return nil, repository.ErrNotFound
}

func (f *FakeRepo) ListBySchoolIDs(_ context.Context, ids []uint) ([]models.IntegrationClient, error) {
	out := []models.IntegrationClient{}
	for _, c := range f.Clients {
		if slices.Contains(ids, c.SchoolID) {
			out = append(out, *c)
		}
	}
	return out, nil
}

func (f *FakeRepo) ListAll(context.Context) ([]models.IntegrationClient, error) {
	out := []models.IntegrationClient{}
	for _, c := range f.Clients {
		out = append(out, *c)
	}
	return out, nil
}

func (f *FakeRepo) Revoke(_ context.Context, id uint, at time.Time) (bool, error) {
	c := f.byID(id)
	if c == nil || c.Status != models.IntegrationClientStatusActive {
		return false, nil
	}
	c.Status = models.IntegrationClientStatusRevoked
	c.RevokedAt = &at
	return true, nil
}

func (f *FakeRepo) TouchLastUsed(_ context.Context, id uint, at time.Time) error {
	if c := f.byID(id); c != nil {
		c.LastUsedAt = &at
	}
	return nil
}

func (f *FakeRepo) LookupCompanies(_ context.Context, number, name string, limit int) ([]models.Company, error) {
	out := []models.Company{}
	for _, c := range f.Companies {
		if (number != "" && c.CorporateNumber == number) || (number == "" && c.Name == name) {
			out = append(out, c)
		}
	}
	return out[:min(len(out), limit)], nil
}

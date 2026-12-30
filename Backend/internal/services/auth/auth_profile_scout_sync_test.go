package auth

import (
	"context"
	"testing"

	"Backend/internal/models"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type scoutSyncerSpy struct {
	syncedUserIDs []uint
}

func (s *scoutSyncerSpy) Sync(_ context.Context, userID uint) {
	s.syncedUserIDs = append(s.syncedUserIDs, userID)
}

// TestUpdateProfile_SyncsScoutIndex は、資格情報だけを更新した場合でも
// スカウト検索のベクトルが再同期されることを検証する (#1094)。
// 資格はベクトル化対象に含まれるため、希望条件の保存契機だけでは古いままになる。
func TestUpdateProfile_SyncsScoutIndex(t *testing.T) {
	t.Setenv("USER_SECRET", "user-secret")

	user := &models.User{ID: 7, Email: "student@example.com", Name: "学生", TargetLevel: "新卒"}
	service := NewAuthService(&userRepoAuthStub{user: user}, &pendingRepoAuthStub{}, nil)
	spy := &scoutSyncerSpy{}
	service.SetScoutIndexSyncer(spy)

	_, err := service.UpdateProfile(UpdateProfileRequest{
		UserID:                 7,
		CertificationsAcquired: "基本情報技術者",
	})
	require.NoError(t, err)

	assert.Equal(t, []uint{7}, spy.syncedUserIDs)
}

// TestUpdateProfile_WithoutSyncerConfigured は、RAG未設定環境でも
// プロフィール更新が成功することを検証する。
func TestUpdateProfile_WithoutSyncerConfigured(t *testing.T) {
	t.Setenv("USER_SECRET", "user-secret")

	user := &models.User{ID: 7, Email: "student@example.com", Name: "学生", TargetLevel: "新卒"}
	service := NewAuthService(&userRepoAuthStub{user: user}, &pendingRepoAuthStub{}, nil)

	resp, err := service.UpdateProfile(UpdateProfileRequest{
		UserID:                 7,
		CertificationsAcquired: "基本情報技術者",
	})
	require.NoError(t, err)
	assert.Equal(t, "基本情報技術者", resp.CertificationsAcquired)
}

// TestUpdateProfile_DoesNotSyncOnFailure は、保存に失敗した場合に
// インデックス同期を行わないことを検証する。
func TestUpdateProfile_DoesNotSyncOnFailure(t *testing.T) {
	service := NewAuthService(&userRepoAuthStub{}, &pendingRepoAuthStub{}, nil)
	spy := &scoutSyncerSpy{}
	service.SetScoutIndexSyncer(spy)

	_, err := service.UpdateProfile(UpdateProfileRequest{UserID: 999})
	require.Error(t, err)
	assert.Empty(t, spy.syncedUserIDs)
}

// SOCAIAGENT-989: ドメインで決まった所属（school_id）は、学校名を変えない更新で消さない。
// 名前の再解決は一致しなければ nil になるため、そのまま書くと所属とプランを失う。
func TestUpdateProfile_KeepsSchoolIDWhenSchoolNameUnchanged(t *testing.T) {
	t.Setenv("USER_SECRET", "user-secret")
	id := uint(9)

	t.Run("名前が同じなら保つ", func(t *testing.T) {
		user := &models.User{ID: 7, Email: "s@example.com", Name: "学生", TargetLevel: "新卒", SchoolName: "既定名", SchoolID: &id}
		service := NewAuthService(&userRepoAuthStub{user: user}, &pendingRepoAuthStub{}, nil)
		_, err := service.UpdateProfile(UpdateProfileRequest{UserID: 7, SchoolName: "既定名"})
		require.NoError(t, err)
		require.NotNil(t, user.SchoolID)
		assert.Equal(t, id, *user.SchoolID)
	})
	t.Run("名前を変えたら解決し直す", func(t *testing.T) {
		user := &models.User{ID: 7, Email: "s@example.com", Name: "学生", TargetLevel: "新卒", SchoolName: "既定名", SchoolID: &id}
		service := NewAuthService(&userRepoAuthStub{user: user}, &pendingRepoAuthStub{}, nil)
		_, err := service.UpdateProfile(UpdateProfileRequest{UserID: 7, SchoolName: "別の学校"})
		require.NoError(t, err)
		assert.Nil(t, user.SchoolID)
	})
}

// SOCAIAGENT-989: 自己申告の学校名では、ドメインで所属を決める学校（契約プランが付く）へは入れない。
func TestUpdateProfile_CannotSelfDeclareDomainManagedSchool(t *testing.T) {
	t.Setenv("USER_SECRET", "user-secret")
	domains := "b.example.com"
	repo := &orgScopedSchoolRepo{schools: []models.School{
		{ID: 1, Name: "自由校", OrganizationID: models.DefaultOrganizationID},
		{ID: 2, Name: "契約校", OrganizationID: models.DefaultOrganizationID, EmailDomains: domains},
	}}
	newSvc := func(user *models.User) *AuthService {
		service := NewAuthService(&userRepoAuthStub{user: user}, &pendingRepoAuthStub{}, nil)
		service.SetSchoolRepo(repo)
		return service
	}

	user := &models.User{ID: 7, Email: "s@example.com", Name: "学生", TargetLevel: "新卒"}
	_, err := newSvc(user).UpdateProfile(UpdateProfileRequest{UserID: 7, SchoolName: "契約校"})
	require.NoError(t, err)
	assert.Nil(t, user.SchoolID, "ドメイン管理の学校は自己申告で入れない")

	_, err = newSvc(user).UpdateProfile(UpdateProfileRequest{UserID: 7, SchoolName: "自由校"})
	require.NoError(t, err)
	require.NotNil(t, user.SchoolID)
	assert.Equal(t, uint(1), *user.SchoolID)
}

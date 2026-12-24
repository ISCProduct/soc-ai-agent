package repository

import (
	"maps"
	"testing"

	"Backend/internal/models"
)

// SOCAIAGENT-968 のレビュー: 管理画面のユーザー編集は、DB に書く内容・応答・監査ログを同じ changes から作る。
// 監査ログには変えた項目だけを残す（変えていない項目を読んだ時点の値で残すと、別の管理者の変更と食い違う）。
func TestAdminUserChanges_AuditFieldsOnlyChanged(t *testing.T) {
	role := models.UserRoleStaff
	got := AdminUserChanges{Role: &role}.AuditFields()
	if want := map[string]any{"role": models.UserRoleStaff}; !maps.Equal(got, want) {
		t.Errorf("AuditFields = %v, want %v", got, want)
	}
	if got := (AdminUserChanges{}).AuditFields(); len(got) != 0 {
		t.Errorf("何も変えていないのに記録する: %v", got)
	}
}

func TestChanges_ApplyToOnlySetFields(t *testing.T) {
	school := uint(3)
	u := &models.User{Name: "元の名前", Role: models.UserRoleStudent, IsAdmin: true, SchoolName: "元の学校", TargetLevel: "新卒"}
	name := "新しい名前"
	AdminUserChanges{Name: &name}.ApplyTo(u)
	if u.Name != "新しい名前" || u.Role != models.UserRoleStudent || !u.IsAdmin || u.SchoolName != "元の学校" {
		t.Errorf("管理画面の changes が、無い項目まで変えた: %+v", u)
	}
	level := "中途"
	ProfileChanges{TargetLevel: &level, SetSchoolID: true, SchoolID: &school}.ApplyTo(u)
	if u.TargetLevel != "中途" || u.SchoolID == nil || *u.SchoolID != 3 || u.Name != "新しい名前" {
		t.Errorf("プロフィールの changes の反映が違う: %+v", u)
	}
	ProfileChanges{}.ApplyTo(u)
	if u.SchoolID == nil {
		t.Error("SetSchoolID が false なのに school_id を消した")
	}
}

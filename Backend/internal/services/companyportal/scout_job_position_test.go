package companyportal

import (
	"context"
	"errors"
	"testing"
	"time"

	"Backend/internal/models"

	"gorm.io/gorm"
)

// 求人の紐づけ（SOCAIAGENT-1045）。自社の公開中の求人だけ添えられ、それ以外は区別のない同じエラーで保存しない。
func newScoutJobFixture() (*ScoutService, *fakeScoutStore, map[uint]*models.CompanyJobPosition) {
	jobs := map[uint]*models.CompanyJobPosition{
		10: {ID: 10, CompanyID: 1, Title: "Webエンジニア", IsActive: true, DataStatus: JobStatusPublished},
		11: {ID: 11, CompanyID: 2, Title: "他社の求人", IsActive: true, DataStatus: JobStatusPublished},
		12: {ID: 12, CompanyID: 1, Title: "下書きの求人", IsActive: true, DataStatus: JobStatusDraft},
		13: {ID: 13, CompanyID: 1, Title: "掲載終了の求人", IsActive: false, DataStatus: JobStatusPublished},
		14: {ID: 14, CompanyID: 1, Title: "削除した求人", IsActive: true, DataStatus: JobStatusPublished,
			DeletedAt: gorm.DeletedAt{Time: time.Unix(1, 0), Valid: true}},
	}
	store := newFakeScoutStore()
	store.jobs = jobs
	svc := NewScoutService(
		store,
		fakeVisible{ok: true},
		fakeUserReader{user: &models.User{ID: 101, Name: "山田"}},
		fakeCompanyReader{company: &models.Company{ID: 1, Name: "デモ株式会社"}, jobs: jobs},
		nil,
		"",
	)
	return svc, store, jobs
}

func TestScoutService_Send_求人の紐づけ(t *testing.T) {
	tests := []struct {
		name    string
		jobID   uint
		wantErr error
		wantJob *uint
	}{
		{name: "求人なし", jobID: 0},
		{name: "自社の公開中", jobID: 10, wantJob: new(uint(10))},
		{name: "他社", jobID: 11, wantErr: ErrScoutJobUnavailable},
		{name: "下書き", jobID: 12, wantErr: ErrScoutJobUnavailable},
		{name: "非公開（掲載終了）", jobID: 13, wantErr: ErrScoutJobUnavailable},
		{name: "削除済み", jobID: 14, wantErr: ErrScoutJobUnavailable},
		{name: "存在しないID", jobID: 999, wantErr: ErrScoutJobUnavailable},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc, store, _ := newScoutJobFixture()
			res, err := svc.Send(context.Background(), 1, 9, SendScoutInput{UserID: 101, Message: "本文", JobPositionID: tt.jobID})
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("err = %v, want %v", err, tt.wantErr)
			}
			if tt.wantErr != nil {
				if len(store.scouts) != 0 {
					t.Fatalf("失敗時にスカウトを保存している: %d件", len(store.scouts))
				}
				return
			}
			got := res.Scout.JobPositionID
			if (got == nil) != (tt.wantJob == nil) || (got != nil && *got != *tt.wantJob) {
				t.Fatalf("JobPositionID = %v, want %v", got, tt.wantJob)
			}
			if len(store.scouts) != 1 {
				t.Fatalf("保存件数 = %d", len(store.scouts))
			}
		})
	}
}

// 求人を添えても24時間の再送制限は変わらない。
func TestScoutService_Send_求人を添えても再送制限は維持(t *testing.T) {
	svc, _, _ := newScoutJobFixture()
	in := SendScoutInput{UserID: 101, Message: "本文", JobPositionID: 10}
	if _, err := svc.Send(context.Background(), 1, 9, in); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Send(context.Background(), 1, 9, in); !errors.Is(err, ErrScoutCooldown) {
		t.Fatalf("err = %v, want %v", err, ErrScoutCooldown)
	}
}

// 送信後に求人が非公開・削除になったら、学生側にも企業側にも求人名を出さない。
func TestScoutService_一覧の求人名は公開中のときだけ(t *testing.T) {
	tests := []struct {
		name   string
		change func(j *models.CompanyJobPosition)
		want   string
	}{
		{name: "公開中のまま", change: func(*models.CompanyJobPosition) {}, want: "Webエンジニア"},
		{name: "下書きに戻した", change: func(j *models.CompanyJobPosition) { j.DataStatus = JobStatusDraft }, want: ""},
		{name: "掲載終了", change: func(j *models.CompanyJobPosition) { j.IsActive = false }, want: ""},
		{name: "削除した", change: func(j *models.CompanyJobPosition) { j.DeletedAt = gorm.DeletedAt{Time: time.Unix(1, 0), Valid: true} }, want: ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc, _, jobs := newScoutJobFixture()
			if _, err := svc.Send(context.Background(), 1, 9, SendScoutInput{UserID: 101, Message: "本文", JobPositionID: 10}); err != nil {
				t.Fatal(err)
			}
			tt.change(jobs[10])

			student, _, err := svc.ListStudentScouts(101, 30, 0)
			if err != nil || len(student) != 1 {
				t.Fatalf("student list: %v %d", err, len(student))
			}
			if student[0].JobTitle != tt.want {
				t.Errorf("学生側の求人名 = %q, want %q", student[0].JobTitle, tt.want)
			}
			company, _, err := svc.ListCompanyScouts(context.Background(), 1, 30, 0)
			if err != nil || len(company) != 1 {
				t.Fatalf("company list: %v %d", err, len(company))
			}
			if company[0].JobTitle != tt.want {
				t.Errorf("企業側の求人名 = %q, want %q", company[0].JobTitle, tt.want)
			}
		})
	}
}

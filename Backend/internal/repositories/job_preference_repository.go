package repositories

import (
	"Backend/internal/jobpref"
	"context"

	"gorm.io/gorm"
)

// JobPreferenceRepository は、本人が選んだ職種と、その職種の募集がある企業を読む（SOCAIAGENT-670。読み取り専用）。
type JobPreferenceRepository struct {
	db *gorm.DB
}

func NewJobPreferenceRepository(db *gorm.DB) *JobPreferenceRepository {
	return &JobPreferenceRepository{db: db}
}

// SessionJobCategoryID は、セッションで本人が選んだ職種。選んでいなければ 0。
func (r *JobPreferenceRepository) SessionJobCategoryID(sessionID string) (uint, error) {
	return NewConversationContextRepository(r.db).GetJobCategoryID(sessionID)
}

// CompanyIDsHiringCategory は、companyIDs のうち、その職種の募集がある企業。
// 選んだ職種が大分類・小分類のどちらでも当たるよう、同じ職種・その子・その親の募集を対象にする。
// 募集として数えるのは、学生に見える求人（有効・公開済み・削除されていない）だけ。企業検索の職種の条件
// （company_search_repository.go の jobCategoryCondition）と同じにする。削除・非公開・下書きの求人しか無い企業に
// 職種の加点を付けない（SOCAIAGENT-961）。
func (r *JobPreferenceRepository) CompanyIDsHiringCategory(companyIDs []uint, jobCategoryID uint) (map[uint]bool, error) {
	out := map[uint]bool{}
	if len(companyIDs) == 0 || jobCategoryID == 0 {
		return out, nil
	}
	var ids []uint
	err := r.db.Raw(`SELECT DISTINCT p.company_id
		FROM company_job_positions p
		LEFT JOIN job_categories jc ON jc.id = p.job_category_id
		WHERE p.company_id IN ?
		  AND p.is_active = true AND p.data_status = 'published' AND p.deleted_at IS NULL
		  AND p.job_category_id > 0
		  AND (p.job_category_id = ?
		       OR jc.parent_id = ?
		       OR p.job_category_id = (SELECT parent_id FROM job_categories WHERE id = ?))`,
		companyIDs, jobCategoryID, jobCategoryID, jobCategoryID).Scan(&ids).Error
	if err != nil {
		return nil, err
	}
	for _, id := range ids {
		out[id] = true
	}
	return out, nil
}

// SessionPreference は、推薦に使う本人の希望（SOCAIAGENT-850）。
// 分野・勤務地は chat_session_preferences、職種は会話コンテキスト。希望の行が無い・確認の答え待ちなら空（段で並べない）。
func (r *JobPreferenceRepository) SessionPreference(ctx context.Context, userID uint, sessionID string) (jobpref.Preference, error) {
	row, err := NewChatSessionPreferenceRepository(r.db).Find(ctx, userID, sessionID)
	if err != nil || row == nil || row.Confirming() {
		return jobpref.Preference{}, err
	}
	pref := jobpref.Preference{
		Industries:  jobpref.SplitStored(row.Industries),
		Prefectures: jobpref.SplitStored(row.Prefectures),
		UpdatedAt:   row.UpdatedAt,
	}
	jobID, err := NewConversationContextRepository(r.db.WithContext(ctx)).GetJobCategoryID(sessionID)
	if err != nil {
		return jobpref.Preference{}, err
	}
	if jobID != 0 {
		pref.JobCategoryID = jobID
		var name string
		if err := r.db.WithContext(ctx).Table("job_categories").Select("name").Where("id = ?", jobID).Limit(1).Scan(&name).Error; err != nil {
			return jobpref.Preference{}, err
		}
		pref.JobName = name
	}
	return pref, nil
}

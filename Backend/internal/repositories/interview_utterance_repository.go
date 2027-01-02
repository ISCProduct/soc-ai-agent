package repositories

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"strconv"
	"sync"
	"time"

	"Backend/internal/models"

	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type InterviewUtteranceRepository struct {
	db *gorm.DB
	// lockDB は GET_LOCK 専用。問い合わせ用プールと分ける。
	// 同じプールだと、ロックが接続を握ったまま続きの読み取りが空き接続を待ち、保存が止まる。
	lockOnce sync.Once
	lockDB   *sql.DB
	lockErr  error
}

func NewInterviewUtteranceRepository(db *gorm.DB) *InterviewUtteranceRepository {
	return &InterviewUtteranceRepository{db: db}
}

// Create は発話を保存する。同じ (session_id, client_utterance_id) の再送は no-op にする(#1476)。
//
// クライアントは保存失敗を再試行するが、「DBへは書けたが応答だけ失われた」失敗が混ざるため、
// 追記のままだと再試行で同じ発言がもう一件入る。一意制約に当たったら成功として扱う。
// clause.OnConflict{DoNothing:true} は MySQL では INSERT IGNORE になり、
// 一意制約以外のエラー（型不一致・切り詰め等）まで警告へ落として無言で壊れた行を作るため使わない。
func (r *InterviewUtteranceRepository) Create(utterance *models.InterviewUtterance) error {
	return createUtteranceIdempotent(r.db, utterance)
}

// CreateAll は1ターンの発話（ユーザー → 面接官）を1つのトランザクションで保存する（#1969）。
// 途中で失敗したら全件を戻し、回答だけが残って直前の質問が欠けた書き起こしにならないようにする。
// 1件ずつの再送の no-op（Create と同じ一意制約の扱い）はそのまま効く。
func (r *InterviewUtteranceRepository) CreateAll(utterances []*models.InterviewUtterance) error {
	return r.db.Transaction(func(tx *gorm.DB) error {
		for _, u := range utterances {
			if err := createUtteranceIdempotent(tx, u); err != nil {
				return err
			}
		}
		return nil
	})
}

func createUtteranceIdempotent(db *gorm.DB, utterance *models.InterviewUtterance) error {
	return db.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "session_id"}, {Name: "client_utterance_id"}},
		DoUpdates: clause.Assignments(map[string]any{"id": gorm.Expr("id")}),
	}).Create(utterance).Error
}

// 保存ロック用プールの上限。問い合わせ用プール（DB_MAX_OPEN_CONNS）とは別に RDS の接続枠を使うので、
// 同時に保存処理へ入る面接の数だけにする。埋まったら realtimeLockConnWait だけ待ってエラーにし、
// クライアントは同じ発話 ID で再送する（重複保存はしない）。
// 本番 db.t4g.micro（max_connections 約85）で 2 タスクなら (30+5)×2=70 本に収まる。
const defaultRealtimeLockMaxConns = 5

// realtimeLockConnWait はロック用の空き接続を待つ上限。GET_LOCK 自体の待ち（10秒）とは別。
var realtimeLockConnWait = 10 * time.Second

// realtimeLockReleaseTimeout は RELEASE_LOCK の上限。応答が無くても接続を閉じればロックは外れる。
const realtimeLockReleaseTimeout = 3 * time.Second

// LockRealtimeSave は同じ面接の Realtime 発話保存を、別プロセスとも直列にする。
func (r *InterviewUtteranceRepository) LockRealtimeSave(ctx context.Context, sessionID uint) (func(), error) {
	sqlDB, err := r.realtimeLockDB(ctx)
	if err != nil {
		return nil, err
	}
	connCtx, cancel := context.WithTimeout(ctx, realtimeLockConnWait)
	conn, err := sqlDB.Conn(connCtx)
	cancel()
	if err != nil {
		return nil, err
	}
	name := fmt.Sprintf("soc-rt-save-%d", sessionID)
	var got sql.NullInt64
	if err := conn.QueryRowContext(ctx, "SELECT GET_LOCK(?, 10)", name).Scan(&got); err != nil {
		_ = conn.Close()
		return nil, err
	}
	if !got.Valid || got.Int64 != 1 {
		_ = conn.Close()
		return nil, fmt.Errorf("realtime save lock timeout")
	}
	return func() {
		releaseCtx, cancel := context.WithTimeout(context.Background(), realtimeLockReleaseTimeout)
		defer cancel()
		_, _ = conn.ExecContext(releaseCtx, "SELECT RELEASE_LOCK(?)", name)
		_ = conn.Close()
	}, nil
}

// realtimeLockDB は保存ロック専用の接続を返す。DSN が取れないときだけ問い合わせ用プールを使う。
func (r *InterviewUtteranceRepository) realtimeLockDB(ctx context.Context) (*sql.DB, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	r.lockOnce.Do(func() {
		dialector, ok := r.db.Dialector.(*mysql.Dialector)
		if !ok || dialector.DSN == "" {
			r.lockDB, r.lockErr = r.db.DB()
			return
		}
		r.lockDB, r.lockErr = openRealtimeLockDB(dialector.DSN)
	})
	return r.lockDB, r.lockErr
}

func openRealtimeLockDB(dsn string) (*sql.DB, error) {
	db, err := sql.Open("mysql", dsn)
	if err != nil {
		return nil, err
	}
	maxOpen := defaultRealtimeLockMaxConns
	if value, err := strconv.Atoi(os.Getenv("DB_REALTIME_LOCK_MAX_CONNS")); err == nil && value > 0 {
		maxOpen = value
	}
	db.SetMaxOpenConns(maxOpen)
	db.SetMaxIdleConns(min(2, maxOpen))
	db.SetConnMaxLifetime(5 * time.Minute)
	return db, nil
}

func (r *InterviewUtteranceRepository) FindBySessionID(sessionID uint) ([]models.InterviewUtterance, error) {
	var utterances []models.InterviewUtterance
	// サーバーは1ターンの user と ai を続けて保存するので、created_at が同じミリ秒になりうる。
	// 同値の順序は SQL では決まらないため、id で並びを固定する（#1969）。
	err := r.db.Where("session_id = ?", sessionID).Order("created_at ASC, id ASC").Find(&utterances).Error
	return utterances, err
}

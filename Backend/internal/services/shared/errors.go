package shared

import (
	"errors"

	"Backend/domain/repository"
)

// ErrForbidden は複数のサービスクラスタ・コントローラで共有される汎用の権限エラー。
// Repository も返すため、定義は domain/repository にあり、ここは同じ値を指す。
var ErrForbidden = repository.ErrForbidden

// ErrNotFound は複数のサービスクラスタ・コントローラで共有される汎用のnot-foundエラー。
var ErrNotFound = errors.New("not found")

// ErrSessionFinished は終了済みの面接セッションに対する操作（Turn等）が試みられたことを表す。
// controller で 409 Conflict を返すために使用する（#1019）。
var ErrSessionFinished = errors.New("session already finished")

// ErrDuplicateActiveApplication は同一ユーザー・同一企業に進行中の応募が既にある状態での
// 再応募を表す。controller で 409 Conflict (duplicate_active_application) を返すために使用する（#1017）。
var ErrDuplicateActiveApplication = errors.New("duplicate_active_application")

// ErrMatchCompanyMismatch は応募の match_id と company_id が別の企業を指している入力の誤り。
// controller で 400 を返すために使う（DB 障害の 500 と分ける。SOCAIAGENT-967）。
var ErrMatchCompanyMismatch = errors.New("match_id と company_id が一致しません")

// ValidationError はユーザー入力起因のエラーを表す。controller で 422 を返すために使用する。
type ValidationError struct {
	Message string
}

func (e *ValidationError) Error() string { return e.Message }

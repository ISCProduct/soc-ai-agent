package resume

import (
	"Backend/domain/repository"
	"Backend/internal/models"
	"Backend/internal/netsafe"
	"Backend/internal/openai"
	"Backend/internal/safego"
	"Backend/internal/services/company"
	"Backend/internal/services/costs"
	"Backend/internal/services/piimask"
	"Backend/internal/services/shared"
	"Backend/internal/usagectx"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"mime/multipart"
	"net"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// allowedMIMETypes はアップロード可能なファイルタイプ
var allowedMIMETypes = map[string]bool{
	"application/pdf":    true,
	"application/msword": true,
	"application/vnd.openxmlformats-officedocument.wordprocessingml.document": true,
}

// pdfMagicBytes はPDFファイルの先頭シグネチャ（%PDF）
var pdfMagicBytes = []byte{0x25, 0x50, 0x44, 0x46}

// validateFileUpload はMIMEタイプとファイルシグネチャ（magic bytes）を検証する。
// Content-Type が空や application/octet-stream でも、magic bytes が一致すれば許可する。
func validateFileUpload(fileHeader *multipart.FileHeader) error {
	f, err := fileHeader.Open()
	if err != nil {
		return fmt.Errorf("failed to open uploaded file: %w", err)
	}
	defer f.Close()

	buf := make([]byte, 4)
	if _, err := io.ReadFull(f, buf); err != nil {
		return &shared.ValidationError{Message: "ファイルが小さすぎるか破損しています"}
	}

	magicOK := bytes.HasPrefix(buf, pdfMagicBytes) ||
		bytes.HasPrefix(buf, []byte{0x50, 0x4B, 0x03, 0x04}) || // DOCX (ZIP)
		bytes.HasPrefix(buf, []byte{0xD0, 0xCF, 0x11, 0xE0}) // DOC (OLE2)
	if magicOK {
		return nil
	}

	mimeType := fileHeader.Header.Get("Content-Type")
	if allowedMIMETypes[mimeType] {
		return &shared.ValidationError{Message: "ファイル内容が PDF / Word 形式と一致しません"}
	}
	return &shared.ValidationError{Message: "PDF または Word（.doc/.docx）のみアップロードできます"}
}

// lookupIP / isInternalIP は netsafe の共通実装へ寄せた(#1408)。
// 同じ判定が2箇所にあると、片方だけ直したときに気付けない。
// テストからの差し替えは netsafe.LookupIP を使う。
// テストから差し替えるため var のまま残す。既定は共通実装。
var lookupIP = netsafe.LookupIP

func isInternalIP(ip net.IP) bool { return netsafe.IsInternalIP(ip) }

// validateURL はSSRF対策のためURLスキームとIPアドレス範囲を検証する。
// ホスト名がIPリテラルでない場合は名前解決を行い、解決された全IPを検証する
// （ホスト名だけを見て素通りさせないことで内部IPへのDNS解決を防ぐ）。
func validateURL(rawURL string) error {
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return fmt.Errorf("invalid URL: %w", err)
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return &shared.ValidationError{Message: "only http/https URLs are allowed"}
	}
	host := parsed.Hostname()
	if ip := net.ParseIP(host); ip != nil {
		if isInternalIP(ip) {
			return &shared.ValidationError{Message: "requests to internal IP addresses are not allowed"}
		}
		return nil
	}
	ips, err := lookupIP(host)
	if err != nil {
		return &shared.ValidationError{Message: "failed to resolve host"}
	}
	for _, ip := range ips {
		if isInternalIP(ip) {
			return &shared.ValidationError{Message: "requests to internal IP addresses are not allowed"}
		}
	}
	return nil
}

// validatePathInDir はpathがdir配下であることを確認する（パストラバーサル対策）
func validatePathInDir(path, dir string) error {
	cleanPath := filepath.Clean(path)
	cleanDir := filepath.Clean(dir)
	if !strings.HasPrefix(cleanPath, cleanDir+string(filepath.Separator)) && cleanPath != cleanDir {
		return fmt.Errorf("path %q is outside allowed directory", path)
	}
	return nil
}

// resumeCrossFeature は履歴書レビューがフライホイールへ繋ぐ面。
// 具象は flywheel.CrossFeatureIntegrationService。テストではスタブを差し込む。
type resumeCrossFeature interface {
	ResolveDiagnosisSessionID(userID uint) (string, error)
	UpdateScoresFromResumeReview(userID uint, chatSessionID string, review *models.ResumeReview, items []models.ResumeReviewItem) error
	BuildResumeContextFromUser(userID uint) string
}

// MatchingRunner は履歴書スコア反映後の再マッチング面（面接側と同型）。
type MatchingRunner interface {
	CalculateMatching(ctx context.Context, userID uint, sessionID string) error
}

type ResumeService struct {
	repo           repository.ResumeRepository
	storageDir     string
	aiClient       *openai.Client
	s3             *s3Storage
	s3Err          error
	crossFeature   resumeCrossFeature
	matchingRunner MatchingRunner
	jobs           shared.JobEnqueuer
	aiBudget       costs.AIBudgetStatusProvider
	validator      *company.CompanyValidationService
	companyRepo    shared.CompanyBriefReader
	persona        PersonaEnsurer
	provisioner    CompanyProvisioner
	// subjects は伏字の辞書に使う、学生の登録情報（氏名・メール・学校名）を読む。無ければ規則だけで伏字にする
	subjects piimask.SubjectReader

	// personaFailures は求める人材像の生成に失敗した企業の記録。
	// 記録しないとレビューのたびに再試行する（1レビューで最大2回）。
	personaMu       sync.RWMutex
	personaFailures map[uint]time.Time
}

// CompanyProvisioner は DB に無い企業を取得して登録する。
//
// 実装は CompanyInfoFetcher.ProvisionByName。gBizinfo（無料）を優先し、
// 足りなければ AI 検索へ落ちる。取得結果は companies に保存されるため、
// 以後その企業は履歴書レビュー・企業検索・マッチング・面接ヒントのすべてから
// 追加コストなしで参照できる。
type CompanyProvisioner interface {
	ProvisionByName(ctx context.Context, companyName string) (*models.Company, error)
}

// SetCompanyProvisioner は未登録企業の取得・登録器を注入する（オプション）。
func (s *ResumeService) SetCompanyProvisioner(p CompanyProvisioner) {
	s.provisioner = p
}

// PersonaEnsurer は企業の「求める人材像」(CompanyWeightProfile) を用意する。
//
// 実装は JobFetchService.FetchAndSavePersona で、DB に保存済みの企業情報だけを
// 材料に安いモデルで1回生成し、結果を company_weight_profiles に保存する
// （Web検索はしない）。2回目以降は AI を呼ばずに DB から返る。
type PersonaEnsurer interface {
	FetchAndSavePersona(ctx context.Context, companyID uint, forceRefresh bool) (*models.CompanyWeightProfile, error)
}

// personaFailureTTL は求める人材像の生成に失敗した企業を再試行しない期間。
const personaFailureTTL = 10 * time.Minute

func (s *ResumeService) markPersonaFailed(companyID uint) {
	s.personaMu.Lock()
	defer s.personaMu.Unlock()
	if s.personaFailures == nil {
		s.personaFailures = map[uint]time.Time{}
	}
	now := time.Now()
	for id, at := range s.personaFailures {
		if now.Sub(at) > personaFailureTTL {
			delete(s.personaFailures, id)
		}
	}
	s.personaFailures[companyID] = now
}

func (s *ResumeService) recentlyFailedPersona(companyID uint) bool {
	s.personaMu.RLock()
	defer s.personaMu.RUnlock()
	at, ok := s.personaFailures[companyID]
	return ok && time.Since(at) <= personaFailureTTL
}

// SetPersonaEnsurer は求める人材像の生成器を注入する（オプション）。
func (s *ResumeService) SetPersonaEnsurer(p PersonaEnsurer) {
	s.persona = p
}

// SetCrossFeatureService 機能間連携サービスを注入する（オプション）
func (s *ResumeService) SetCrossFeatureService(cf resumeCrossFeature) {
	s.crossFeature = cf
}

// SetMatchingRunner は履歴書→スコア反映後の再マッチングを注入する（オプション）。
func (s *ResumeService) SetMatchingRunner(m MatchingRunner) {
	s.matchingRunner = m
}

// SetJobEnqueuer は再マッチングの永続キュー投入先を設定する（SOCAIAGENT-824）。
func (s *ResumeService) SetJobEnqueuer(j shared.JobEnqueuer) {
	s.jobs = j
}

// requestRematch は再マッチングをキューへ投入し、できなければその場の goroutine で実行する。
func (s *ResumeService) requestRematch(userID, orgID uint, sessionID string) {
	if s.jobs != nil {
		err := s.jobs.EnqueueMatchingRecalc(userID, orgID, sessionID)
		if err == nil {
			return
		}
		log.Printf("[Resume] enqueue rematch failed, fallback goroutine: %v\n", err)
	}
	safego.Go(func() {
		if err := s.matchingRunner.CalculateMatching(s.rematchContext(userID, orgID), userID, sessionID); err != nil {
			log.Printf("[Resume] rematch after review failed user=%d session=%s: %v\n", userID, sessionID, err)
		}
	})
}

// SetAIBudget は履歴書後の再マッチングで AI 理由を作る前の予算判定を設定する。
func (s *ResumeService) SetAIBudget(p costs.AIBudgetStatusProvider) {
	s.aiBudget = p
}

// rematchContext は履歴書後の再マッチング用 context（面接側と同じ配賦）。
func (s *ResumeService) rematchContext(userID, organizationID uint) context.Context {
	ctx := usagectx.WithActor(context.Background(), userID, organizationID)
	return costs.WithUserAIBudgetCheck(ctx, s.aiBudget, userID)
}

// SetCompanyValidator 企業実在確認サービスを注入する（オプション）
func (s *ResumeService) SetCompanyValidator(v *company.CompanyValidationService) {
	s.validator = v
}

// SetCompanyRepo 企業共有キャッシュ参照用リポジトリを注入する（オプション）
func (s *ResumeService) SetCompanyRepo(r shared.CompanyBriefReader) {
	s.companyRepo = r
}

func (s *ResumeService) lookupCompanyBriefFromCache(companyName string) string {
	if s.companyRepo == nil {
		return ""
	}
	name := strings.TrimSpace(companyName)
	if name == "" {
		return ""
	}
	comp, err := s.companyRepo.FindByName(name)
	if err != nil || comp == nil {
		return ""
	}
	var profile *models.CompanyWeightProfile
	if p, err := s.companyRepo.GetWeightProfile(comp.ID, nil); err == nil {
		profile = p
	}
	// 未生成なら1回だけ作る（#1124）。
	//
	// brief の「重視傾向」が企業の求める人材像そのもので、これが無いと
	// レビューは業種・事業内容だけを見た一般論になる。実測では 842社中
	// 90社(10.7%)しか持っていなかった。
	//
	// 生成は DB の企業情報だけを材料にした安いモデルの1コールで、結果は
	// DB に保存され全学生のレビューで使い回される。失敗してもレビューは
	// 続行する（重視傾向が無い状態に戻るだけ）。
	if profile == nil && s.persona != nil && !s.recentlyFailedPersona(comp.ID) {
		ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
		defer cancel()
		if p, err := s.persona.FetchAndSavePersona(ctx, comp.ID, false); err == nil {
			profile = p
		} else {
			// 失敗を覚えておく。この関数は1レビューで最大2回呼ばれるうえ、
			// 記録しないとレビューのたびに再試行し続ける
			s.markPersonaFailed(comp.ID)
			log.Printf("[Resume] persona ensure failed company_id=%d: %v", comp.ID, err)
		}
	}
	return company.BuildCompanyBrief(comp, profile)
}

func NewResumeService(repo repository.ResumeRepository, storageDir string, aiClient *openai.Client) *ResumeService {
	if strings.TrimSpace(storageDir) == "" {
		storageDir = "storage/resumes"
	}
	s3Store, s3Err := newS3StorageFromEnv(context.Background())
	return &ResumeService{
		repo:       repo,
		storageDir: storageDir,
		aiClient:   aiClient,
		s3:         s3Store,
		s3Err:      s3Err,
	}
}

type ResumeUploadResult struct {
	Document *models.ResumeDocument `json:"document"`
}

func (s *ResumeService) EnsureDocumentOwner(documentID uint, requestingUserID uint) error {
	if _, err := s.repo.FindDocumentByIDForUser(documentID, requestingUserID); err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return shared.ErrForbidden
		}
		return err
	}
	return nil
}

// ensureRealCompany は企業名が指定されている場合に実在確認を行い、正規化名を返す。
// 企業名が空の場合（職種のみレビュー）はそのまま通す。
// provisionTimeout は未登録企業の取得に与える時間（#1124）。
//
// この処理はレスポンスの最初の1バイトを書く前に走る。CloudFront の
// origin_read_timeout と staging の nginx proxy_read_timeout がどちらも 60秒なので、
// それを超えるとエッジが接続を切り、コード側が返すエラーメッセージは
// ユーザーに届かない（静的エラーページに差し替わる）。
// エッジの上限より短くして、必ず自前のメッセージを返せるようにする。
const provisionTimeout = 40 * time.Second

// ctx は呼び出し元リクエストのもの。ユーザーが離脱したら取得も止める。
func (s *ResumeService) ensureRealCompany(ctx context.Context, companyName string) (string, error) {
	name := strings.TrimSpace(companyName)
	if name == "" {
		return "", nil
	}
	if s.validator == nil {
		return "", &shared.ValidationError{Message: "企業の実在確認機能が利用できません。しばらくしてから再度お試しください"}
	}
	// まず DB だけで確定させる（#1124）。
	//
	// 従来は DB に無いと Web検索で実在確認だけを行い、**結果を捨てていた**。
	// 1コールあたり約3万入力トークン払って真偽値しか得られず、企業情報が無いので
	// レビューは一般論になり、次に同じ企業名が来ればまた払っていた。
	result, err := s.validator.ValidateFromDB(name)
	if err != nil {
		return "", err
	}
	if result != nil && result.Exists {
		if strings.TrimSpace(result.CanonicalName) != "" {
			return result.CanonicalName, nil
		}
		return name, nil
	}

	// DB に無ければ取得して登録する。取得結果は companies に保存されるので、
	// 以後この企業は企業検索・マッチング・面接ヒントからも参照できる。
	if s.provisioner == nil {
		return "", &shared.ValidationError{Message: "登録されていない企業名です。企業を検索して候補から選択してください"}
	}
	provisionCtx, cancel := context.WithTimeout(ctx, provisionTimeout)
	defer cancel()
	company, err := s.provisioner.ProvisionByName(provisionCtx, name)
	if err != nil {
		log.Printf("[Resume] company provision failed name=%q: %v", name, err)
		return "", &shared.ValidationError{Message: "企業情報を取得できませんでした。企業名を確認するか、企業を検索して候補から選択してください"}
	}
	return company.Name, nil
}

type AnnotatedFile struct {
	Reader      io.ReadSeeker
	Size        int64
	ContentType string
	Filename    string
	CloseFunc   func() error
}

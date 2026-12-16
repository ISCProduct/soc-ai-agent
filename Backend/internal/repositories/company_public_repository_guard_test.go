package repositories

import (
	"go/ast"
	"go/parser"
	"go/token"
	"reflect"
	"sort"
	"testing"
)

// promotedWithoutGuard は、CompanyPublicRepository が上書きせずに基底（CompanyRepository）から引き継ぐメソッド。
// これらにはゲスト投稿のガードも登記照合のゲート（SOCAIAGENT-617）も掛からない。
// 学生向けの導線は狭いインターフェース（CompanyBriefReader など）で受けているので今は漏れていないが、
// 基底にメソッドを足したら、ここに載せる前に「ゲート付きで上書きする」か「学生向けに使わない」かを決めること。
var promotedWithoutGuard = map[string]bool{
	// 集計・件数（企業の行を返さない）
	"CountL1Coverage": true, "CountPublished": true, "CountPublishedJobPositions": true,
	"CountPublishedWithoutWeightProfile": true, "CountWeightProfiles": true,
	// 書き込み（学生向けの導線からは呼ばない）
	"Create": true, "CreateJobPosition": true, "CreateOrUpdateWeightProfile": true, "DeleteJobPosition": true,
	"FillCorporateNumberIfEmpty": true, "ResetRegistryStatus": true, "SaveRegistryCheck": true,
	"Update": true, "UpdateJobPosition": true,
	// 企業情報の取得結果・企業の自己申告の保存（SOCAIAGENT-957。取得処理と企業ポータルから呼ぶ）
	"SaveFetchedInfo": true, "SaveSelfDeclaredProfile": true,
	// 重視度のプロファイル（企業の行は返さない。マッチングの計算に使う）
	"GetWeightProfile": true, "GetWeightProfilesByCompanyIDs": true,
	// 管理画面・バッチ向けの一覧（学生向けは CompanyQueryRepository / CompanySearchRepository / FindAllPublished のゲート付きの経路を使う）
	"DB": true, "FindAllActive": true, "FindAllPublished": true, "FindJobPositionByCompanyAndTitle": true,
	"FindJobPositionsByCompany": true, "ListActiveFiltered": true, "ListActiveIndustries": true,
	"ListActiveMissingFetchCandidates": true, "ListJobPositions": true, "ListJobPositionsPage": true, "ListPublishedL1WarmCandidates": true,
}

// overriddenWithGuard は、ゲスト投稿のガードと登記照合のゲートの両方を掛けて上書きしているメソッド。
var overriddenWithGuard = []string{
	"FindAllActiveNames", "FindByCorporateNumber", "FindByID", "FindByIDs", "FindByName", "FindJobPositionByID",
}

// CompanyPublicRepository の公開メソッドは「ガード付きで上書きした」か「許可リストに載せた」かのどちらか（#2859 のレビュー）。
// 基底にメソッドが足されると、ここで落ちて判断を求める（ガード無しのまま学生向けに漏れないように）。
func TestCompanyPublicRepository_EveryMethodIsGuardedOrAllowed(t *testing.T) {
	overridden := declaredMethods(t, "company_public_repository.go", "CompanyPublicRepository")
	if got := sortedNames(overridden); !reflect.DeepEqual(got, overriddenWithGuard) {
		t.Fatalf("ガード付きで上書きしたメソッド = %v, want %v", got, overriddenWithGuard)
	}

	typ := reflect.TypeOf(&CompanyPublicRepository{})
	var unguarded []string
	for i := range typ.NumMethod() {
		name := typ.Method(i).Name
		if !overridden[name] && !promotedWithoutGuard[name] {
			unguarded = append(unguarded, name)
		}
	}
	if len(unguarded) > 0 {
		t.Fatalf("ガード無しで引き継いでいるメソッドがある: %v。CompanyPublicRepository でゲスト投稿のガードと"+
			"登記照合のゲートを掛けて上書きするか、学生向けに使わないなら promotedWithoutGuard に理由つきで載せる", unguarded)
	}
}

// declaredMethods は file で recv 型に宣言されたメソッドの名前（埋め込みから引き継いだものは含まない）。
func declaredMethods(t *testing.T, file, recv string) map[string]bool {
	t.Helper()
	f, err := parser.ParseFile(token.NewFileSet(), file, nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]bool{}
	for _, d := range f.Decls {
		fn, ok := d.(*ast.FuncDecl)
		if !ok || fn.Recv == nil || len(fn.Recv.List) != 1 || !fn.Name.IsExported() {
			continue
		}
		if star, ok := fn.Recv.List[0].Type.(*ast.StarExpr); ok {
			if id, ok := star.X.(*ast.Ident); ok && id.Name == recv {
				out[fn.Name.Name] = true
			}
		}
	}
	return out
}

func sortedNames(m map[string]bool) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

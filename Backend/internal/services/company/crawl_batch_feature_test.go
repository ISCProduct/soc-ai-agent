package company

import (
	"context"
	"slices"
	"testing"

	"Backend/internal/models"
	"Backend/internal/usagectx"
)

// SOCAIAGENT-894（#3063 のレビュー）: 一括の企業情報取得（fetch_info_all）は、機能名を付けずに FetchAndSave を呼ぶ。
// companyfetch は機能名が無ければ company_search / company_parse を付けるので、その費用はバッチの上限に数えられる
// （この PR の前は unknown で、上限に数えていなかった）。
func TestCrawlBatchAIFeatures_機能名の無いバッチの呼び出しも上限に数える(t *testing.T) {
	svc := newDeadlineCrawlService(1)
	var batchCtx context.Context
	if err := svc.forEachActiveCompanyAIPage(200, func(ctx context.Context, _ models.Company) error {
		batchCtx = ctx
		return nil
	}, "fetch_info_all"); err != nil {
		t.Fatal(err)
	}
	if batchCtx == nil {
		t.Fatal("バッチが企業を処理していない")
	}
	if f := usagectx.Feature(batchCtx); f != usagectx.Feature(context.Background()) {
		t.Fatalf("バッチの ctx の機能名 = %q。前提（機能名なしで呼ぶ）が変わったので、このテストを見直すこと", f)
	}
	// companyfetch の SearchLiteJSON・ExtractJSON・ParseJSON などが付ける機能名
	for _, def := range []string{usagectx.FeatureCompanySearch, usagectx.FeatureCompanyParse} {
		recorded := usagectx.Feature(usagectx.WithDefaultFeature(batchCtx, def))
		if !slices.Contains(crawlBatchAIFeatures, recorded) {
			t.Errorf("バッチの呼び出しが %q で記録され、上限（%v）に数えられない", recorded, crawlBatchAIFeatures)
		}
	}
}

// オンデマンド補完は自分の機能名を付けてから検索・パースを呼ぶ。companyfetch はそれを上書きしないので、
// 検索とパースの費用は同じ機能名にまとまり、クロールのバッチの上限には数えない。
func TestCrawlBatchAIFeatures_オンデマンド補完は数えない(t *testing.T) {
	ctx := usagectx.WithFeature(context.Background(), featureOnDemandFill)
	for _, def := range []string{usagectx.FeatureCompanySearch, usagectx.FeatureCompanyParse} {
		recorded := usagectx.Feature(usagectx.WithDefaultFeature(ctx, def))
		if recorded != featureOnDemandFill {
			t.Errorf("記録される機能名 = %q, want %q", recorded, featureOnDemandFill)
		}
		if slices.Contains(crawlBatchAIFeatures, recorded) {
			t.Errorf("オンデマンド補完（%q）がバッチの上限に数えられている", recorded)
		}
	}
}

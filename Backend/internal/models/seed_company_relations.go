package models

import (
	"errors"
	"fmt"
	"slices"

	"gorm.io/gorm"
)

// FactRelationDescSuffix はシードの関係の説明の末尾。シードの行を見分けるのに使う（SOCAIAGENT-1000）。
const FactRelationDescSuffix = "（出所: 公開情報）"

type factCapitalRelationSpec struct {
	parentCorpNum string
	parentName    string
	childCorpNum  string
	childName     string
	relationType  string
	ratio         float64
	note          string
}

type factBusinessRelationSpec struct {
	fromCorpNum  string
	fromName     string
	toCorpNum    string
	toName       string
	relationType string
	note         string
}

// 公開されているグループ体制・子会社一覧等に基づく資本関係（法人番号で特定）。
//
// 追加・変更時は必ず次の 2 点を満たすこと。description に「出所: 公開情報」が付くため、
// 裏取りのないレコードを入れると誤情報が信頼ラベル付きで本番に出る。
//  1. 法人番号を国税庁「法人番号システムWeb-API」で実在確認する
//     (検査用数字だけなら TestSeedCompanyRelationsCorporateNumbers が自動検証する)
//  2. 資本関係そのものを有価証券報告書・グループ会社一覧などの一次情報で確認する
//     (取引先であることと資本関係があることは別物)
var factCapitalRelations = []factCapitalRelationSpec{
	{
		parentCorpNum: "1180301018771", parentName: "トヨタ自動車株式会社",
		childCorpNum: "7180301018923", childName: "トヨタテクニカルディベロップメント株式会社",
		relationType: "capital_subsidiary", ratio: 100,
		note: "トヨタ自動車の完全子会社",
	},
	{
		parentCorpNum: "3180301014273", parentName: "株式会社豊田自動織機",
		childCorpNum: "5180301014305", childName: "株式会社豊田自動織機ＩＴソリューションズ",
		relationType: "capital_subsidiary", ratio: 100,
		note: "豊田自動織機の子会社",
	},
	{
		parentCorpNum: "7010401022916", parentName: "日本電気株式会社",
		childCorpNum: "7010601022674", childName: "ＮＥＣソリューションイノベータ株式会社",
		relationType: "capital_subsidiary", ratio: 100,
		note: "NECの連結子会社",
	},
	{
		parentCorpNum: "4010001073486", parentName: "株式会社三菱ＵＦＪフィナンシャル・グループ",
		childCorpNum: "6010001008770", childName: "三菱ＵＦＪ信託銀行株式会社",
		relationType: "capital_subsidiary", ratio: 100,
		note: "MUFGグループの連結子会社",
	},
	{
		parentCorpNum: "4010001073486", parentName: "株式会社三菱ＵＦＪフィナンシャル・グループ",
		childCorpNum: "8010001000016", childName: "三菱ＵＦＪニコス株式会社",
		relationType: "capital_subsidiary", ratio: 100,
		note: "MUFGグループの連結子会社",
	},
	{
		parentCorpNum: "7010001034964", parentName: "ヤマトホールディングス株式会社",
		childCorpNum: "9010601029263", childName: "ヤマトシステム開発株式会社",
		relationType: "capital_subsidiary", ratio: 100,
		note: "ヤマトホールディングスグループの子会社",
	},
	{
		parentCorpNum: "1010001034730", parentName: "株式会社内田洋行",
		childCorpNum: "3010401099784", childName: "株式会社内田洋行ＩＴソリューションズ",
		relationType: "capital_subsidiary", ratio: 100,
		note: "内田洋行の子会社",
	},
	{
		parentCorpNum: "8011001058176", parentName: "パーソルホールディングス株式会社",
		childCorpNum: "3180001032055", childName: "パーソルクロステクノロジー株式会社",
		relationType: "capital_subsidiary", ratio: 100,
		note: "パーソルホールディングスグループの子会社",
	},
}

var factBusinessRelations = []factBusinessRelationSpec{
	{
		fromCorpNum: "6010001008770", fromName: "三菱ＵＦＪ信託銀行株式会社",
		toCorpNum: "8010001000016", toName: "三菱ＵＦＪニコス株式会社",
		relationType: "business_partner",
		note:         "MUFGグループ内の金融サービス連携",
	},
}

// 2025年3月期のNTTデータグループ有価証券報告書「関係会社の状況」に記載された
// 連結子会社。親会社・子会社名と法人番号を照合し、出資比率も同報告書に合わせる。
// 出典: https://www.nttdata.com/global/ja/-/media/nttdataglobal-ja/files/investors/library/asr/2025/yuho2025_all.pdf?rev=fdcd8d6dec834f61b5141b58f76c0f81
// 初期シードが既に存在する環境にも追加できるよう、従来の初回投入分とは分けている。
var supplementalFactCapitalRelations = []factCapitalRelationSpec{
	{
		parentCorpNum: "9010601021385", parentName: "株式会社ＮＴＴデータグループ",
		childCorpNum: "6010601062093", childName: "株式会社ＮＴＴデータ",
		relationType: "capital_subsidiary", ratio: 100,
		note: "有価証券報告書（2025年3月期）に連結子会社として記載（議決権所有割合100%、2025年3月31日現在）",
	},
	{
		parentCorpNum: "9010601021385", parentName: "株式会社ＮＴＴデータグループ",
		childCorpNum: "2011101056358", childName: "株式会社ＮＴＴデータ・アイ",
		relationType: "capital_subsidiary", ratio: 100,
		note: "有価証券報告書（2025年3月期）に連結子会社として記載（議決権所有割合100%、2025年3月31日現在）",
	},
	{
		parentCorpNum: "9010601021385", parentName: "株式会社ＮＴＴデータグループ",
		childCorpNum: "6010601032609", childName: "ＮＴＴデータ・カスタマサービス株式会社",
		relationType: "capital_subsidiary", ratio: 100,
		note: "有価証券報告書（2025年3月期）に連結子会社として記載（議決権所有割合100%、2025年3月31日現在）",
	},
	{
		parentCorpNum: "9010601021385", parentName: "株式会社ＮＴＴデータグループ",
		childCorpNum: "4010001012386", childName: "株式会社ＮＴＴデータ・フィナンシャルテクノロジー",
		relationType: "capital_subsidiary", ratio: 100,
		note: "有価証券報告書（2025年3月期）に連結子会社として記載（議決権所有割合100%、2025年3月31日現在）",
	},
	{
		parentCorpNum: "9010601021385", parentName: "株式会社ＮＴＴデータグループ",
		childCorpNum: "7010001130664", childName: "株式会社ＮＴＴデータ先端技術",
		relationType: "capital_subsidiary", ratio: 100,
		note: "有価証券報告書（2025年3月期）に連結子会社として記載（議決権所有割合100%、2025年3月31日現在）",
	},
	{
		parentCorpNum: "9010601021385", parentName: "株式会社ＮＴＴデータグループ",
		childCorpNum: "9020001021753", childName: "株式会社ＮＴＴデータＭＳＥ",
		relationType: "capital_subsidiary", ratio: 45,
		note: "有価証券報告書（2025年3月期）に連結子会社として記載（議決権所有割合45%、2025年3月31日現在）",
	},
}

// SeedCapitalRelationCorporateNumbers はシードの資本関係の親子の法人番号を返す。
// 推定の比率を空に戻すマイグレーション（20261216100000）がシードの行を除外する条件と突き合わせる（SOCAIAGENT-1000）。
func SeedCapitalRelationCorporateNumbers() [][2]string {
	pairs := make([][2]string, 0, len(factCapitalRelations)+len(supplementalFactCapitalRelations))
	for _, spec := range append(slices.Clone(factCapitalRelations), supplementalFactCapitalRelations...) {
		pairs = append(pairs, [2]string{spec.parentCorpNum, spec.childCorpNum})
	}
	return pairs
}

// SeedCapitalRelation はシードの資本関係1件を、保存するときの値で表す。
type SeedCapitalRelation struct {
	ParentCorporateNumber string
	ChildCorporateNumber  string
	RelationType          string
	Ratio                 float64
	Description           string
}

// SeedCapitalRelations はシードの資本関係を、upsertFactCapitalRelation が保存する値（種別・比率・説明）で返す。
// 説明が書き換わったシードの行を戻すマイグレーション（20261216100100）と突き合わせる（SOCAIAGENT-1001）。
func SeedCapitalRelations() []SeedCapitalRelation {
	specs := append(slices.Clone(factCapitalRelations), supplementalFactCapitalRelations...)
	out := make([]SeedCapitalRelation, 0, len(specs))
	for _, spec := range specs {
		relationType := spec.relationType
		if !IsCapitalRelationType(relationType) {
			relationType = "capital_affiliate"
		}
		out = append(out, SeedCapitalRelation{
			ParentCorporateNumber: spec.parentCorpNum,
			ChildCorporateNumber:  spec.childCorpNum,
			RelationType:          relationType,
			Ratio:                 spec.ratio,
			Description:           spec.note + FactRelationDescSuffix,
		})
	}
	return out
}

// seedCompanyRelations は公開情報に基づく実在企業の関係を投入する（冪等）。
func seedCompanyRelations(db *gorm.DB) error {
	if err := db.Where("description LIKE ?", "%開発用シード%").Delete(&CompanyRelation{}).Error; err != nil {
		return err
	}

	var factCount int64
	if err := db.Model(&CompanyRelation{}).
		Where("description LIKE ?", "%"+FactRelationDescSuffix).
		Count(&factCount).Error; err != nil {
		return err
	}
	if factCount == 0 {
		for _, spec := range factCapitalRelations {
			if err := upsertFactCapitalRelation(db, spec); err != nil {
				return fmt.Errorf("capital relation %s→%s: %w", spec.parentCorpNum, spec.childCorpNum, err)
			}
		}
		for _, spec := range factBusinessRelations {
			if err := upsertFactBusinessRelation(db, spec); err != nil {
				return fmt.Errorf("business relation %s→%s: %w", spec.fromCorpNum, spec.toCorpNum, err)
			}
		}
	}

	for _, spec := range supplementalFactCapitalRelations {
		if err := upsertFactCapitalRelation(db, spec); err != nil {
			return fmt.Errorf("supplemental capital relation %s→%s: %w", spec.parentCorpNum, spec.childCorpNum, err)
		}
	}

	return nil
}

// keepSeededRelation は、シードの投入で既存の行を書き換えないかを返す（SOCAIAGENT-1001）。
// 出典を確かめた行（EDINET・確認済み CSV。SourceRank 2）と、より確かな値に無効にされた行（is_active=false。
// EDINET の取り込みが付ける印）は、起動のたびのシードで書き戻さない・有効に戻さない。
func keepSeededRelation(existing CompanyRelation) bool {
	return existing.SourceRank() == 2 || !existing.IsActive
}

func upsertFactCapitalRelation(db *gorm.DB, spec factCapitalRelationSpec) error {
	parentID, err := ensureCompanyByCorporateNumber(db, spec.parentCorpNum, spec.parentName)
	if err != nil {
		return err
	}
	childID, err := ensureCompanyByCorporateNumber(db, spec.childCorpNum, spec.childName)
	if err != nil {
		return err
	}

	relationType := spec.relationType
	if !IsCapitalRelationType(relationType) {
		relationType = "capital_affiliate"
	}

	description := spec.note + FactRelationDescSuffix
	ratio := spec.ratio

	// 同じ2社の資本関係を両方向・全種別で読む。どれかが確認済み（SourceRank 2。EDINET・確認済み CSV）なら、
	// 種別・向きが違ってもシードは何も書かない（確認済みの関連会社の横に、シードの子会社が並ばないように。SOCAIAGENT-1001）。
	var pair []CompanyRelation
	if err := db.Where("((parent_id = ? AND child_id = ?) OR (parent_id = ? AND child_id = ?)) AND relation_type LIKE ?",
		parentID, childID, childID, parentID, "capital%").Find(&pair).Error; err != nil {
		return err
	}
	var existing *CompanyRelation
	for i := range pair {
		if pair[i].SourceRank() == 2 {
			return nil
		}
		if existing == nil && pair[i].ParentID != nil && *pair[i].ParentID == parentID &&
			pair[i].ChildID != nil && *pair[i].ChildID == childID && pair[i].RelationType == relationType {
			existing = &pair[i]
		}
	}
	if existing != nil {
		if keepSeededRelation(*existing) {
			return nil
		}
		existing.Description = description
		existing.Ratio = &ratio
		existing.IsActive = true
		return db.Save(existing).Error
	}

	return db.Create(&CompanyRelation{
		ParentID:     &parentID,
		ChildID:      &childID,
		RelationType: relationType,
		Ratio:        &ratio,
		Description:  description,
		IsActive:     true,
	}).Error
}

func upsertFactBusinessRelation(db *gorm.DB, spec factBusinessRelationSpec) error {
	fromID, err := ensureCompanyByCorporateNumber(db, spec.fromCorpNum, spec.fromName)
	if err != nil {
		return err
	}
	toID, err := ensureCompanyByCorporateNumber(db, spec.toCorpNum, spec.toName)
	if err != nil {
		return err
	}

	description := spec.note + FactRelationDescSuffix
	relationType := spec.relationType
	if relationType == "" {
		relationType = "business_partner"
	}

	var existing CompanyRelation
	err = db.Where("from_id = ? AND to_id = ? AND relation_type = ?", fromID, toID, relationType).
		First(&existing).Error
	if err == nil {
		if keepSeededRelation(existing) {
			return nil
		}
		existing.Description = description
		existing.IsActive = true
		return db.Save(&existing).Error
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return err
	}

	return db.Create(&CompanyRelation{
		FromID:       &fromID,
		ToID:         &toID,
		RelationType: relationType,
		Description:  description,
		IsActive:     true,
	}).Error
}

func ensureCompanyByCorporateNumber(db *gorm.DB, corpNum, name string) (uint, error) {
	var company Company
	err := db.Where("corporate_number = ?", corpNum).First(&company).Error
	if err == nil {
		return company.ID, nil
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return 0, err
	}

	// 法人番号が未設定の既存行（L1カタログ等）を名称で補完
	if err := db.Where("corporate_number = '' AND name = ?", name).First(&company).Error; err == nil {
		company.CorporateNumber = corpNum
		if saveErr := db.Save(&company).Error; saveErr != nil {
			return 0, saveErr
		}
		return company.ID, nil
	} else if !errors.Is(err, gorm.ErrRecordNotFound) {
		return 0, err
	}

	company = Company{
		Name:            name,
		CorporateNumber: corpNum,
		IsActive:        true,
		DataStatus:      "published",
		SourceType:      "public_registry",
		IsProvisional:   false,
	}
	if err := db.Create(&company).Error; err != nil {
		return 0, err
	}
	return company.ID, nil
}

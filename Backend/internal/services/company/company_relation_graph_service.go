package company

import (
	"Backend/domain/repository"
	"Backend/internal/companyfetch"
	"Backend/internal/config"
	"Backend/internal/models"
	"fmt"
	"maps"
	"sort"
)

// RelationGraphMaxDepth/MaxNodes はデフォルト値。環境変数で上書き可能。
var (
	RelationGraphMaxDepth = 4
	RelationGraphMaxNodes = 60
)

func init() {
	RelationGraphMaxDepth = config.RelationGraphMaxDepth()
	RelationGraphMaxNodes = config.RelationGraphMaxNodes()
}

// RelationGraphNode はグラフ上の1企業ノード。
type RelationGraphNode struct {
	ID         uint   `json:"id"`
	Name       string `json:"name"`
	MarketType string `json:"market_type,omitempty"`
	IsListed   bool   `json:"is_listed"`
	IsFocus    bool   `json:"is_focus"`
}

// RelationGraphCapitalEdge は資本関係の1辺（親→子）。
type RelationGraphCapitalEdge struct {
	ParentID     uint     `json:"parent_id"`
	ChildID      uint     `json:"child_id"`
	RelationType string   `json:"relation_type"`
	Ratio        *float64 `json:"ratio,omitempty"`
}

// RelationGraphBusinessEntry は起点企業から見た取引関係1件（多段階化はしない）。
type RelationGraphBusinessEntry struct {
	CompanyID    uint   `json:"company_id"`
	Name         string `json:"name"`
	RelationType string `json:"relation_type"`
	Description  string `json:"description,omitempty"`
}

// CompanyRelationGraph は起点企業を中心にした資本関係グラフ + 直接の取引関係。
type CompanyRelationGraph struct {
	CompanyID         uint                         `json:"company_id"`
	Nodes             []RelationGraphNode          `json:"nodes"`
	CapitalEdges      []RelationGraphCapitalEdge   `json:"capital_edges"`
	BusinessRelations []RelationGraphBusinessEntry `json:"business_relations"`
	Truncated         bool                         `json:"truncated"`
	// 取引先が公開条件を満たす場合だけ true（表示上限とは独立）。
	hasRegisteredBusinessPartners bool
	businessTruncated             bool
	capitalNodeIDs                map[uint]struct{}
	businessNodeIDs               map[uint]struct{}
}

// CompanyRelationGraphService は起点企業から資本関係を多段階（親会社→子会社→孫会社等）に辿り、
// 相関図表示用のグラフ構造を組み立てる。
type CompanyRelationGraphService struct {
	companyRepo  repository.CompanyRepository
	relationRepo repository.CompanyRelationRepository
	// excludeNode が true の企業は枠に入れず、経由にも使わない（相関図の国の機関・閉鎖企業除外など）。
	excludeNode func(*models.Company, *models.CompanyMarketInfo) bool
}

func NewCompanyRelationGraphService(companyRepo repository.CompanyRepository, relationRepo repository.CompanyRelationRepository) *CompanyRelationGraphService {
	return &CompanyRelationGraphService{companyRepo: companyRepo, relationRepo: relationRepo}
}

// SetExcludeNode は BFS 中に除外する企業の判定を設定する。未設定なら除外しない。
func (s *CompanyRelationGraphService) SetExcludeNode(fn func(*models.Company, *models.CompanyMarketInfo) bool) {
	s.excludeNode = fn
}

// BuildGraph は companyID を起点に資本関係を BFS で辿ったグラフを返す。
// 取引関係は起点企業から直接分のみ付加する（取引先の取引先までは辿らない）。
func (s *CompanyRelationGraphService) BuildGraph(companyID uint) (*CompanyRelationGraph, error) {
	return s.buildGraph(companyID, false)
}

func (s *CompanyRelationGraphService) buildGraph(companyID uint, includeBusinessNodes bool) (*CompanyRelationGraph, error) {
	graph := &CompanyRelationGraph{
		CompanyID:         companyID,
		Nodes:             []RelationGraphNode{},
		CapitalEdges:      []RelationGraphCapitalEdge{},
		BusinessRelations: []RelationGraphBusinessEntry{},
	}
	nodeSeen := map[uint]struct{}{}
	capitalEdgeSeen := map[string]struct{}{}
	businessSeen := map[string]struct{}{}
	verifiedPartners := map[uint]bool{}

	// companyCache は FindByIDs でバッチ取得した企業をキャッシュする。
	companyCache := map[uint]*models.Company{}
	// marketInfoCache は GetMarketInfoByCompanyIDs でバッチ取得した市場情報をキャッシュする。
	marketInfoCache := map[uint]*models.CompanyMarketInfo{}

	// 起点企業の取得
	focusCompany, err := s.companyRepo.FindByID(companyID)
	if err != nil {
		return nil, fmt.Errorf("company not found (id=%d): %w", companyID, err)
	}
	companyCache[companyID] = focusCompany

	// addNode はキャッシュ済みの企業データでグラフにノードを追加する。
	// 除外対象は枠に数えず、経由にも使わない（呼び出し側が SetExcludeNode で指定）。
	addNode := func(id uint, limit int) bool {
		if _, ok := nodeSeen[id]; ok {
			return true
		}
		company, ok := companyCache[id]
		if !ok {
			return false
		}
		market := marketInfoCache[id]
		if s.excludeNode != nil && s.excludeNode(company, market) {
			return false
		}
		if len(nodeSeen) >= limit {
			graph.Truncated = true
			return false
		}
		marketType := ""
		isListed := false
		if market != nil {
			marketType = market.MarketType
			isListed = market.IsListed
		}
		nodeSeen[id] = struct{}{}
		graph.Nodes = append(graph.Nodes, RelationGraphNode{
			ID:         id,
			Name:       company.Name,
			MarketType: marketType,
			IsListed:   isListed,
			IsFocus:    id == companyID,
		})
		return true
	}

	// 起点の市場情報もバッチで取得
	initMarket, err := s.relationRepo.GetMarketInfoByCompanyIDs([]uint{companyID})
	if err == nil {
		for k, v := range initMarket {
			marketInfoCache[k] = v
		}
	}
	addNode(companyID, RelationGraphMaxNodes)

	type queueItem struct {
		id    uint
		depth int
	}
	queued := map[uint]struct{}{companyID: {}}
	queue := []queueItem{{id: companyID, depth: 0}}

	for len(queue) > 0 {
		// BFS の各段で、キュー内の全ノードの関係をバッチ取得する
		var currentBatch []queueItem
		for len(queue) > 0 {
			currentBatch = append(currentBatch, queue[0])
			queue = queue[1:]
		}
		if len(currentBatch) == 0 {
			break
		}

		batchIDs := make([]uint, len(currentBatch))
		for i, item := range currentBatch {
			batchIDs[i] = item.id
		}

		// このバッチの全関係をまとめて取得（N+1 → 1クエリ）
		allRelations, err := s.relationRepo.GetRelationsByCompanyIDs(batchIDs)
		if err != nil {
			return nil, err
		}

		// 関係に出現する企業IDを収集し、未取得分をバッチで取得
		needIDs := map[uint]struct{}{}
		for _, rel := range allRelations {
			for _, id := range rel.CompanyIDs() {
				if _, ok := companyCache[id]; !ok {
					needIDs[id] = struct{}{}
				}
			}
		}
		if len(needIDs) > 0 {
			ids := make([]uint, 0, len(needIDs))
			for id := range needIDs {
				ids = append(ids, id)
			}
			companies, err := s.companyRepo.FindByIDs(ids)
			if err != nil {
				return nil, err
			}
			for i := range companies {
				companyCache[companies[i].ID] = &companies[i]
			}
			marketInfos, err := s.relationRepo.GetMarketInfoByCompanyIDs(ids)
			if err == nil {
				for k, v := range marketInfos {
					marketInfoCache[k] = v
				}
			}
		}

		// 関係をグループ化して各ノードの処理
		relByCompany := map[uint][]models.CompanyRelation{}
		for _, rel := range allRelations {
			for _, id := range batchIDs {
				if rel.InvolvesCompany(id) {
					relByCompany[id] = append(relByCompany[id], rel)
				}
			}
		}

		for _, item := range currentBatch {

			for _, rel := range relByCompany[item.id] {
				if models.IsCapitalRelationType(rel.RelationType) {
					if rel.ParentID == nil || rel.ChildID == nil {
						continue
					}
					edgeKey := fmt.Sprintf("%d-%d-%s", *rel.ParentID, *rel.ChildID, rel.RelationType)
					if _, ok := capitalEdgeSeen[edgeKey]; !ok {
						capitalEdgeSeen[edgeKey] = struct{}{}
						graph.CapitalEdges = append(graph.CapitalEdges, RelationGraphCapitalEdge{
							ParentID:     *rel.ParentID,
							ChildID:      *rel.ChildID,
							RelationType: rel.RelationType,
							Ratio:        rel.PublicRatio(), // 出典の無い比率は返さない（SOCAIAGENT-1001）
						})
					}
					if item.depth >= RelationGraphMaxDepth {
						for _, nextID := range []uint{*rel.ParentID, *rel.ChildID} {
							if nextID != item.id {
								company := companyCache[nextID]
								if company == nil || (s.excludeNode != nil && s.excludeNode(company, marketInfoCache[nextID])) {
									continue
								}
								if _, ok := nodeSeen[nextID]; !ok {
									graph.Truncated = true
								}
							}
						}
						continue
					}
					for _, nextID := range []uint{*rel.ParentID, *rel.ChildID} {
						if nextID == item.id {
							continue
						}
						if !addNode(nextID, RelationGraphMaxNodes) {
							continue
						}
						if _, ok := queued[nextID]; !ok {
							queued[nextID] = struct{}{}
							queue = append(queue, queueItem{id: nextID, depth: item.depth + 1})
						}
					}
					continue
				}

				// 取引関係は起点企業から直接分のみ採用する。
				if item.id != companyID {
					continue
				}
				var partnerID uint
				switch {
				case rel.FromID != nil && *rel.FromID == companyID && rel.ToID != nil:
					partnerID = *rel.ToID
				case rel.ToID != nil && *rel.ToID == companyID && rel.FromID != nil:
					partnerID = *rel.FromID
				default:
					continue
				}
				if partnerID == companyID {
					continue
				}
				key := fmt.Sprintf("%d-%s", partnerID, rel.RelationType)
				partner, ok := companyCache[partnerID]
				if !ok {
					continue
				}
				if s.excludeNode != nil && s.excludeNode(partner, marketInfoCache[partnerID]) {
					continue
				}
				graph.hasRegisteredBusinessPartners = true
				if rel.VerificationStatus == "verified" {
					verifiedPartners[partnerID] = true
				}
				if _, ok := businessSeen[key]; ok {
					continue
				}
				businessSeen[key] = struct{}{}
				graph.BusinessRelations = append(graph.BusinessRelations, RelationGraphBusinessEntry{
					CompanyID:    partnerID,
					Name:         partner.Name,
					RelationType: rel.RelationType,
					Description:  companyfetch.SanitizeRelationDescription(rel.Description),
				})
			}
		}
	}

	graph.capitalNodeIDs = maps.Clone(nodeSeen)
	graph.businessNodeIDs = map[uint]struct{}{}
	if includeBusinessNodes {
		// 資本関係の探索終了後、別枠で公開済みの直接取引先を追加する。
		sort.SliceStable(graph.BusinessRelations, func(i, j int) bool {
			a, b := graph.BusinessRelations[i], graph.BusinessRelations[j]
			if verifiedPartners[a.CompanyID] != verifiedPartners[b.CompanyID] {
				return verifiedPartners[a.CompanyID]
			}
			if a.Name != b.Name {
				return a.Name < b.Name
			}
			return a.CompanyID < b.CompanyID
		})
		for _, relation := range graph.BusinessRelations {
			if _, seen := graph.businessNodeIDs[relation.CompanyID]; seen {
				continue
			}
			if len(graph.businessNodeIDs) >= RelationGraphMaxNodes {
				graph.businessTruncated = true
				break
			}
			if addNode(relation.CompanyID, 2*RelationGraphMaxNodes) {
				graph.businessNodeIDs[relation.CompanyID] = struct{}{}
			}
		}
	}
	return graph, nil
}

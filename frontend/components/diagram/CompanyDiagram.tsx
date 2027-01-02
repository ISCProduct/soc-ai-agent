'use client';

import { useCallback, useMemo, useState, useEffect } from 'react';
import ReactFlow, {
    Node,
    Edge,
    Controls,
    Background,
    MiniMap,
    useNodesState,
    useEdgesState,
    MarkerType,
} from 'reactflow';
import 'reactflow/dist/style.css';
import { Box, Typography, Chip, useMediaQuery } from '@mui/material';
import {
    fetchCompanyRelations,
    fetchCompanyMarketInfo,
    marketColors,
    marketLabels,
    type CapitalRelation,
    type CompanyMarketInfo,
    type MarketType,
} from '@/lib/company/data';
import { formatRelationLabel } from '@/lib/relation-labels';
import { UI } from '@/lib/design/tokens';
import { ratioDisclosure } from '@/lib/company/ratio-disclosure';
import { layoutBusinessGraph, layoutCapitalGraphFromEdges } from '@/lib/relation-graph';
import { edgeTypes } from '@/components/diagram/RelationEdge';
import { RelationTextList, type RelationEdgeData } from '@/components/diagram/RelationTextList';

type DiagramType = 'capital' | 'business';

interface CompanyDiagramProps {
    companyId: number;
    diagramType: DiagramType;
}

/** 起点企業と、直接つながる資本関係、その親会社。ノードとエッジで同じ範囲を使う。 */
function capitalCompanyIds(relations: CapitalRelation[], focusCompanyId: number): number[] {
    const relatedIds = new Set<number>([focusCompanyId]);

    relations.forEach(rel => {
        if (rel.relation_type.startsWith('capital')) {
            if (rel.parent_id === focusCompanyId || rel.child_id === focusCompanyId) {
                if (rel.parent_id) relatedIds.add(rel.parent_id);
                if (rel.child_id) relatedIds.add(rel.child_id);
            }
        }
    });

    // 親会社も追加
    relations.forEach(rel => {
        if (rel.relation_type.startsWith('capital') && rel.child_id && relatedIds.has(rel.child_id)) {
            if (rel.parent_id) relatedIds.add(rel.parent_id);
        }
    });

    return Array.from(relatedIds);
}

function companyFlowNode(
    compId: number,
    focusCompanyId: number,
    marketType: MarketType,
    position: { x: number; y: number },
    name: string,
): Node {
    const isFocusCompany = compId === focusCompanyId;

    return {
        id: String(compId),
        type: 'default',
        position: { x: position.x, y: position.y },
        ariaLabel: `${name}（${marketLabels[marketType]}${isFocusCompany ? '・この企業' : ''}）`,
        data: {
            label: (
                <Box sx={{ textAlign: 'center', p: 1 }}>
                    <Typography
                        variant="body2"
                        sx={{ fontWeight: isFocusCompany ? 'bold' : 'normal', mb: 0.5 }}
                    >
                        {name}
                    </Typography>
                    <Chip
                        label={marketLabels[marketType]}
                        size="small"
                        sx={{
                            bgcolor: marketColors[marketType],
                            color: 'white',
                            fontSize: '10px',
                            height: '20px',
                        }}
                    />
                </Box>
            ),
        },
        style: {
            background: isFocusCompany ? UI.flagTint : '#fff',
            border: `3px solid ${isFocusCompany ? UI.flag : marketColors[marketType]}`,
            borderRadius: '8px',
            padding: '10px',
            minWidth: '200px',
                    },
    };
}

export default function CompanyDiagram({ companyId, diagramType }: CompanyDiagramProps) {
    const [relations, setRelations] = useState<CapitalRelation[]>([]);
    const [marketInfo, setMarketInfo] = useState<CompanyMarketInfo[]>([]);
    const [loading, setLoading] = useState(true);
    const [loadError, setLoadError] = useState<string | null>(null);
    const reduceMotion = useMediaQuery('(prefers-reduced-motion: reduce)');

    useEffect(() => {
        async function loadData() {
            setLoading(true);
            setLoadError(null);
            try {
                const [relationsData, marketData] = await Promise.all([
                    fetchCompanyRelations(),
                    fetchCompanyMarketInfo()
                ]);
                setRelations(relationsData);
                setMarketInfo(marketData);
            } catch (error) {
                setLoadError(error instanceof Error ? error.message : 'データの取得に失敗しました');
                setRelations([]);
                setMarketInfo([]);
            } finally {
                setLoading(false);
            }
        }
        void loadData();
    }, []);

    const getMarketType = useCallback((compId: number): MarketType => {
        const info = marketInfo.find(m => m.company_id === compId);
        return info?.market_type || 'unlisted';
    }, [marketInfo]);

    const getCompanyName = useCallback((compId: number): string => {
        // 関係データから企業名を取得
        for (const rel of relations) {
            if (rel.parent?.id === compId) return rel.parent.name;
            if (rel.child?.id === compId) return rel.child.name;
            if (rel.from?.id === compId) return rel.from.name;
            if (rel.to?.id === compId) return rel.to.name;
        }
        return `企業 ${compId}`;
    }, [relations]);

    const createCapitalNodes = useCallback((focusCompanyId: number): Node[] => {
        // #1022: 親→子の向きで固定配置していた独自ロジックを廃止し、business タブと同様に
        // 起点企業からのBFS距離(layoutCapitalGraphFromEdges)で配置する。起点が子会社でも
        // 親会社が常に上に固定されず、起点企業が常に最上位に来る。
        const involvedCompanies = capitalCompanyIds(relations, focusCompanyId);
        const capitalRelations = relations.filter(rel => rel.relation_type.startsWith('capital'));
        const positions = layoutCapitalGraphFromEdges(focusCompanyId, involvedCompanies, capitalRelations);

        return involvedCompanies.map((compId) => {
            const pos = positions.get(compId) ?? { x: 0, y: 0 };
            return companyFlowNode(compId, focusCompanyId, getMarketType(compId), pos, getCompanyName(compId));
        });
    }, [relations, getMarketType, getCompanyName]);

    const createCapitalEdges = useCallback((focusCompanyId: number): Edge<RelationEdgeData>[] => {
        const relatedIds = new Set(capitalCompanyIds(relations, focusCompanyId));

        return relations
            .filter(rel =>
                rel.relation_type.startsWith('capital') &&
                rel.parent_id && rel.child_id &&
                relatedIds.has(rel.parent_id) && relatedIds.has(rel.child_id)
            )
            .map((rel, idx) => {
                const ratio = ratioDisclosure(rel, { holder: getCompanyName(Number(rel.parent_id)) });
                return {
                id: `capital-${idx}`,
                source: String(rel.parent_id),
                target: String(rel.child_id),
                type: 'custom',
                label: ratio?.short ?? '',
                data: { kind: rel.relation_type === 'capital_affiliate' ? '関連会社' : '子会社', ratioText: ratio?.text, ratioSource: ratio?.source ?? undefined },
                animated: false,
                style: {
                    stroke: UI.inkSoft,
                    strokeWidth: 2,
                    strokeDasharray: rel.relation_type === 'capital_affiliate' ? '5,5' : 'none',
                },
                markerEnd: {
                    type: MarkerType.ArrowClosed,
                    color: UI.inkSoft,
                },
                };
            });
    }, [relations, getCompanyName]);

    const createBusinessNodes = useCallback((focusCompanyId: number): Node[] => {
        const relatedIds = new Set([focusCompanyId]);

        relations.forEach(rel => {
            if (rel.relation_type.startsWith('business')) {
                if (rel.from_id === focusCompanyId) relatedIds.add(rel.to_id!);
                if (rel.to_id === focusCompanyId) relatedIds.add(rel.from_id!);
            }
        });

        // 親会社も追加
        relations.forEach(rel => {
            if (rel.relation_type.startsWith('capital') && rel.child_id && relatedIds.has(rel.child_id)) {
                if (rel.parent_id) relatedIds.add(rel.parent_id);
            }
        });

        // #970: 登録順の円形配置ではなく、起点企業からの関係性(BFS距離)に基づいて配置する
        const involvedCompanies = Array.from(relatedIds);
        const positions = layoutBusinessGraph(focusCompanyId, involvedCompanies, relations);

        return involvedCompanies.map((compId) => {
            const pos = positions.get(compId) ?? { x: 0, y: 0 };
            return companyFlowNode(compId, focusCompanyId, getMarketType(compId), pos, getCompanyName(compId));
        });
    }, [relations, getMarketType, getCompanyName]);

    const createBusinessEdges = useCallback((focusCompanyId: number): Edge<RelationEdgeData>[] => {
        const edges: Edge<RelationEdgeData>[] = [];
        const relatedIds = new Set([focusCompanyId]);

        relations.forEach(rel => {
            if (rel.relation_type.startsWith('business')) {
                if (rel.from_id === focusCompanyId) relatedIds.add(rel.to_id!);
                if (rel.to_id === focusCompanyId) relatedIds.add(rel.from_id!);
            }
        });

        // ビジネス関係のエッジ
        relations.forEach((rel, idx) => {
            if (rel.relation_type.startsWith('business') && rel.from_id && rel.to_id) {
                if (rel.from_id === focusCompanyId || rel.to_id === focusCompanyId ||
                    (relatedIds.has(rel.from_id) && relatedIds.has(rel.to_id))) {
                    edges.push({
                        id: `business-${idx}`,
                        source: String(rel.from_id),
                        target: String(rel.to_id),
                        type: 'custom',
                        label: formatRelationLabel(rel.description, rel.relation_type),
                        data: { kind: '取引' },
                        // 動きを減らす設定では止める。向きは矢印で残る
                        animated: !reduceMotion,
                        style: {
                            stroke: UI.mark,
                            strokeWidth: 2,
                        },
                        markerEnd: {
                            type: MarkerType.ArrowClosed,
                            color: UI.mark,
                        },
                    });
                }
            }
        });

        // 親会社との資本関係
        relations.forEach((rel, idx) => {
            if (rel.relation_type.startsWith('capital') && rel.parent_id && rel.child_id) {
                if (relatedIds.has(rel.child_id) && relatedIds.has(rel.parent_id)) {
                    edges.push({
                        id: `parent-${idx}`,
                        source: String(rel.parent_id),
                        target: String(rel.child_id),
                        type: 'custom',
                        data: { kind: '親会社からの出資' },
                        animated: false,
                        style: {
                            stroke: UI.inkFaint,
                            strokeWidth: 1,
                            strokeDasharray: '2,2',
                        },
                    });
                }
            }
        });

        return edges;
    }, [relations, reduceMotion]);

    const { nodes, edges } = useMemo(() => {
        if (loading || relations.length === 0) {
            return { nodes: [], edges: [] };
        }

        if (diagramType === 'capital') {
            return {
                nodes: createCapitalNodes(companyId),
                edges: createCapitalEdges(companyId),
            };
        } else {
            return {
                nodes: createBusinessNodes(companyId),
                edges: createBusinessEdges(companyId),
            };
        }
    }, [diagramType, companyId, loading, relations, createCapitalNodes, createCapitalEdges, createBusinessNodes, createBusinessEdges]);

    const [flowNodes, setFlowNodes, onNodesChange] = useNodesState(nodes);
    const [flowEdges, setFlowEdges, onEdgesChange] = useEdgesState(edges);

    useEffect(() => {
        setFlowNodes(nodes);
        setFlowEdges(edges);
    }, [nodes, edges, setFlowNodes, setFlowEdges]);

    if (loading) {
        return (
            <Box sx={{ width: '100%', height: '500px', display: 'flex', alignItems: 'center', justifyContent: 'center' }}>
                <Typography>読み込み中...</Typography>
            </Box>
        );
    }

    if (loadError) {
        return (
            <Box sx={{ width: '100%', height: '500px', display: 'flex', alignItems: 'center', justifyContent: 'center' }}>
                <Typography color="error">{loadError}</Typography>
            </Box>
        );
    }

    if (nodes.length === 0) {
        return (
            <Box sx={{ width: '100%', height: '500px', display: 'flex', alignItems: 'center', justifyContent: 'center' }}>
                <Typography>関連企業データがありません</Typography>
            </Box>
        );
    }

    return (
        <Box>
            <Box component="section" aria-label="凡例: 線と枠の意味" sx={{ display: 'flex', gap: 2, flexWrap: 'wrap', fontSize: '14px', color: 'text.secondary', mb: 1 }}>
                {diagramType === 'capital' ? (
                    <>
                        <span>実線: 子会社（矢印は親→子）</span>
                        <span>破線: 関連会社</span>
                        <span>数字: 出典のある保有割合</span>
                    </>
                ) : (
                    <>
                        <span>線: 取引（矢印は取引の向き）</span>
                        <span>点線: 親会社からの出資</span>
                    </>
                )}
                <span>太枠: この企業</span>
                <span>枠の色とラベル: 市場区分</span>
            </Box>
            <Box
                role="group"
                aria-label={`${getCompanyName(companyId)}の${diagramType === 'capital' ? '資本関係の図' : '取引・協力関係の図'}。${flowNodes.length}社・${flowEdges.length}件の関係。図の下の一覧でも同じ内容を確認できます`}
                sx={{ width: '100%', height: '500px' }}
            >
                <ReactFlow
                    nodes={flowNodes}
                    edges={flowEdges}
                    onNodesChange={onNodesChange}
                    onEdgesChange={onEdgesChange}
                    edgeTypes={edgeTypes}
                    fitView
                    minZoom={0.1}
                    maxZoom={2}
                >
                    <Background />
                    <Controls />
                    <MiniMap />
                </ReactFlow>
            </Box>
            <RelationTextList
                edges={flowEdges}
                companyCount={flowNodes.length}
                getCompanyName={getCompanyName}
                focusCompanyId={companyId}
                listMaxHeight={400}
            />
        </Box>
    );
}

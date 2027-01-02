'use client'

import { useEffect, useMemo } from 'react'
import {
  Box,
  Typography,
} from '@mui/material'
import ReactFlow, {
  Node,
  Edge,
  Controls,
  Background,
  MiniMap,
  useNodesState,
  useEdgesState,
} from 'reactflow'
import 'reactflow/dist/style.css'
import {
  type CapitalRelation,
  type CompanyMarketInfo,
} from '@/lib/company/data'
import { edgeTypes } from './CustomEdge'
import { createDiagramData } from './createDiagramData'
import { resolveCompanyNameFromRelations } from '../utils'
import { UI } from '@/lib/design/tokens'
import { RelationLegend } from '@/components/diagram/RelationLegend'
import { RelationTextList, type RelationEdgeData } from '@/components/diagram/RelationTextList'
import { PageLoading } from '@/components/common/PageLoading'

export interface CompanyRelationDiagramProps {
  companyId: string
  type: 'capital' | 'business'
  relations: CapitalRelation[]
  marketInfo: CompanyMarketInfo[]
  loading: boolean
  error: string | null
}

/**
 * 資本 / ビジネス関連図の共通 ReactFlow ビュー。
 */
export default function CompanyRelationDiagram({
  companyId,
  type,
  relations,
  marketInfo,
  loading,
  error,
}: CompanyRelationDiagramProps) {
  const diagram = useMemo(
    () => createDiagramData(companyId, type, relations, marketInfo),
    [companyId, type, relations, marketInfo],
  )

  const [nodes, setNodes, onNodesChange] = useNodesState<Node>([])
  const [edges, setEdges, onEdgesChange] = useEdgesState<RelationEdgeData>([])

  useEffect(() => {
    setNodes(diagram.nodes)
    setEdges(diagram.edges)
  }, [diagram, setNodes, setEdges])

  if (loading) {
    return (
      <PageLoading message="企業の関係図を読み込み中" fullScreen={false} sx={{ minHeight: { xs: 320, sm: 450, md: 600 } }} />
    )
  }

  if (error) {
    return (
      <Box sx={{ height: { xs: 320, sm: 450, md: 600 } }}>
        <Box sx={{ display: 'flex', alignItems: 'center', justifyContent: 'center', height: '100%' }}>
          <Typography color="error">{error}</Typography>
        </Box>
      </Box>
    )
  }

  if (diagram.edges.length === 0) {
    return (
      <Typography color="text.secondary" sx={{ py: 3 }}>
        この企業の{type === 'capital' ? '資本関係' : '取引・協力関係'}はまだ登録されていません。
      </Typography>
    )
  }

  // 凡例は狭い幅で何行にも折り返すため、図の固定高さの枠には入れず、その前に自然な高さで置く
  return (
    <>
      <RelationLegend type={type} />
      <Box
        role="group"
        aria-label={`${type === 'capital' ? '資本関係の図' : '取引・協力関係の図'}。図の下の一覧でも同じ内容を確認できます`}
        sx={{ height: { xs: 320, sm: 450, md: 600 }, border: '1px solid #e0e0e0', borderRadius: 1 }}
      >
        <ReactFlow
          nodes={nodes}
          edges={edges}
          onNodesChange={onNodesChange}
          onEdgesChange={onEdgesChange}
          edgeTypes={edgeTypes}
          fitView
          minZoom={0.05}
          maxZoom={3}
          defaultViewport={{ x: 0, y: 0, zoom: 0.8 }}
          attributionPosition="bottom-right"
          nodesDraggable={true}
          nodesConnectable={false}
          elementsSelectable={true}
        >
          <Background color="#aaa" gap={16} />
          <Controls
            showZoom={true}
            showFitView={true}
            showInteractive={true}
            position="top-right"
          />
          <MiniMap
            nodeColor={(node) => {
              const border = node.style?.border as string
              // createDiagramData のフォーカス枠色（UI.flag）と一致させる
              if (border?.includes(UI.flag)) return UI.flag
              return UI.mark
            }}
            maskColor="rgba(0, 0, 0, 0.1)"
            position="bottom-left"
          />
        </ReactFlow>
      </Box>
    {/* 図と同じ内容の文章による代替（比率は基準日・出典リンクつき）。図の高さは変えず、その下に置く */}
    <RelationTextList
      edges={edges}
      companyCount={diagram.nodes.length}
      getCompanyName={(id) => resolveCompanyNameFromRelations(id, relations)}
      focusCompanyId={Number(companyId)}
      listMaxHeight={400}
    />
    </>
  )
}

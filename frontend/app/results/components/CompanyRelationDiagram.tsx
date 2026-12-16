'use client'

import { useEffect, useMemo } from 'react'
import {
  Box,
  Typography,
  CircularProgress,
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
  marketColors,
  marketLabels,
  type CapitalRelation,
  type CompanyMarketInfo,
  type MarketType,
} from '@/lib/company/data'
import { edgeTypes } from './CustomEdge'
import { createDiagramData } from './createDiagramData'
import { resolveCompanyNameFromRelations } from '../utils'
import { RelationTextList, type RelationEdgeData } from '@/components/diagram/RelationTextList'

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
      <Box sx={{ height: { xs: 320, sm: 450, md: 600 } }}>
        <Box sx={{ display: 'flex', alignItems: 'center', justifyContent: 'center', height: '100%' }}>
          <CircularProgress />
        </Box>
      </Box>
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

  if (diagram.nodes.length === 0) {
    return (
      <Box sx={{ height: { xs: 320, sm: 450, md: 600 } }}>
        <Box sx={{ display: 'flex', alignItems: 'center', justifyContent: 'center', height: '100%' }}>
          <Typography color="text.secondary">
            {type === 'capital'
              ? 'この企業の資本関連情報はありません'
              : 'この企業のビジネス関連情報はありません'}
          </Typography>
        </Box>
      </Box>
    )
  }

  // 凡例は狭い幅で何行にも折り返すため、図の固定高さの枠には入れず、その前に自然な高さで置く
  return (
    <>
      {type === 'capital' ? (
        <Box sx={{ typography: 'caption', mb: 2, display: 'flex', gap: 3, flexWrap: 'wrap' }}>
          <Box sx={{ display: 'flex', alignItems: 'center', gap: 0.5 }}>
            <Box sx={{ width: 40, height: 2, bgcolor: '#555' }} />
            <span>子会社（実線）</span>
          </Box>
          <Box sx={{ display: 'flex', alignItems: 'center', gap: 0.5 }}>
            <Box sx={{ width: 40, height: 2, borderTop: '2px dashed #555' }} />
            <span>関連会社（破線）</span>
          </Box>
          <span>数字は出典のある保有割合（線の上の数字）</span>
          {Object.entries(marketLabels).map(([key, label]) => (
            <Box key={key} sx={{ display: 'flex', alignItems: 'center', gap: 0.5 }}>
              <Box sx={{ width: 16, height: 16, bgcolor: marketColors[key as MarketType], borderRadius: '50%' }} />
              <Typography variant="caption">{label}</Typography>
            </Box>
          ))}
        </Box>
      ) : (
        <Box sx={{ mb: 2, display: 'flex', gap: 2, flexWrap: 'wrap' }}>
          {Object.entries(marketLabels).map(([key, label]) => (
            <Box key={key} sx={{ display: 'flex', alignItems: 'center', gap: 0.5 }}>
              <Box sx={{ width: 16, height: 16, bgcolor: marketColors[key as MarketType], borderRadius: '50%' }} />
              <Typography variant="caption">{label}</Typography>
            </Box>
          ))}
        </Box>
      )}
      <Box
        role="group"
        aria-label={`${type === 'capital' ? '資本関連図' : 'ビジネス関連図'}。図の下の一覧でも同じ内容を確認できます`}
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
              // createDiagramData のフォーカス枠色（#FFC107）と一致させる
              if (border?.includes('#FFC107')) return '#FFC107'
              return '#2196F3'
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

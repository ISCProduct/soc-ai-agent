'use client'

import { ErrorAlert } from '@/components/common/ErrorAlert'
import { FormEvent, useEffect, useId, useRef, useState } from 'react'
import Link from 'next/link'
import { Button, CircularProgress, Link as MuiLink, TextField } from '@mui/material'
import { Alert } from '@/components/common/Alert'
import Close from '@mui/icons-material/Close'
import ExpandMore from '@mui/icons-material/ExpandMore'
import OpenInNew from '@mui/icons-material/OpenInNew'
import { businessText, companyTags, fetchCorrelationCompare, marketLabel, type CorrelationCompare, type CorrelationMap, type CorrelationMode, type CorrelationNode } from '@/lib/company/correlation-map'
import { formatAsOf, ratioDisclosure, safeSourceURL, sourceName } from '@/lib/company/ratio-disclosure'
import { askResearchChat, MAX_RESEARCH_QUESTION_LENGTH, ResearchChatError, type ResearchChatAnswer } from '@/lib/company/research-chat'
import styles from './explorer.module.css'
import { ListSkeleton } from '@/components/common/ListSkeleton'
import { stripSourceNote } from '@/lib/relation-labels'

/** 関係の説明文。根拠が確認できていない行では、本文末尾の出所の断定（「出所: 公開情報」）を出さない。 */
function relationDescription(edge: { description: string; description_known?: boolean; verification_status?: string }): string {
  if (!edge.description_known || !edge.description.trim()) return '内容は未登録'
  const text = edge.verification_status === 'verified' ? edge.description : stripSourceNote(edge.description)
  return text || '内容は未登録'
}

export function CompanyDetails({ node, map, mode, onClose, onFocus }: {
  node: CorrelationNode; map: CorrelationMap; mode: CorrelationMode; onClose: () => void; onFocus: (id: number) => void
}) {
  const [showAllRelations, setShowAllRelations] = useState(false)
  const [showComparison, setShowComparison] = useState(false)
  const [comparison, setComparison] = useState<CorrelationCompare | null>(null)
  const [error, setError] = useState(false)
  const [retry, setRetry] = useState(0)
  const [aiOpen, setAiOpen] = useState(false)
  const [question, setQuestion] = useState('')
  const [asking, setAsking] = useState(false)
  const [askError, setAskError] = useState<string | null>(null)
  const [answer, setAnswer] = useState<ResearchChatAnswer | null>(null)
  const aiHeading = useRef<HTMLHeadingElement>(null)
  const comparisonId = useId()
  const questionFieldId = useId()
  useEffect(() => {
    if (aiOpen) aiHeading.current?.focus()
  }, [aiOpen])
  const focus = map.nodes.find((company) => company.id === map.focus_company_id)!
  useEffect(() => {
    const controller = new AbortController()
    if (node.id === focus.id) return () => controller.abort()
    setComparison(null)
    setError(false)
    fetchCorrelationCompare(focus.id, node.id, controller.signal)
      .then((data) => { if (!controller.signal.aborted) setComparison(data) })
      .catch(() => { if (!controller.signal.aborted) setError(true) })
    return () => controller.abort()
  }, [focus.id, node.id, retry])
  useEffect(() => {
    setQuestion('')
    setAskError(null)
    setAnswer(null)
    setAsking(false)
  }, [node.id, aiOpen])
  const capital = map.capital_edges.filter((edge) => edge.parent_id === node.id || edge.child_id === node.id)
  const business = map.business_edges.filter((edge) => edge.from_id === node.id || edge.to_id === node.id)
  const source = safeSourceURL(node.source_url)
  const closeButton = <Button variant="text" className={styles.closeDetails} startIcon={<Close />} onClick={onClose}>閉じる</Button>

  function relationshipParty(company: CorrelationNode | undefined, label?: string) {
    const origin = company?.id === focus.id
    const selected = company?.id === node.id
    const className = [styles.relationshipCompany, origin && styles.relationshipOrigin, selected && styles.relationshipSelected].filter(Boolean).join(' ')
    return <li className={className}>
      {label && <span className={styles.relationshipRole}>{label}</span>}
      <strong>{company?.name ?? '関連する企業'}</strong>
      {(origin || selected) && <span className={styles.relationshipRole}>{origin && selected ? '（起点・選択中）' : origin ? '（起点）' : '（選択中）'}</span>}
    </li>
  }

  async function onAsk(event: FormEvent) {
    event.preventDefault()
    const text = question.trim()
    if (!text || asking) return
    setAsking(true)
    setAskError(null)
    setAnswer(null)
    try {
      const result = await askResearchChat(node.id, text, {
        compareWith: node.id === focus.id ? undefined : focus.id,
      })
      setAnswer(result)
    } catch (err) {
      setAskError(err instanceof ResearchChatError ? err.message : '質問を送れませんでした。もう一度お試しください。')
    } finally {
      setAsking(false)
    }
  }

  if (aiOpen) return <div className={styles.details}>
    <header className={styles.detailHeader}>
      <span className={styles.context}>{node.name}について</span>
      <h2 className={styles.aiHeading} id="company-details-title" ref={aiHeading} tabIndex={-1}>企業研究AI</h2>
      {closeButton}
    </header>
    <div className={styles.detailBody}>
      <p className={styles.aiNotice}>登録情報と有価証券報告書などの材料だけで答えます。Web検索はしません。回答は参考情報です。</p>
      <Button variant="text" onClick={() => setAiOpen(false)} sx={{ alignSelf: 'flex-start', mb: 1, minHeight: 44 }}>企業情報に戻る</Button>
      <form className={styles.aiForm} onSubmit={onAsk}>
        <TextField
          id={questionFieldId}
          label="質問"
          value={question}
          onChange={(event) => setQuestion(event.target.value)}
          fullWidth
          multiline
          minRows={3}
          inputProps={{ maxLength: MAX_RESEARCH_QUESTION_LENGTH }}
          helperText={`${[...question].length} / ${MAX_RESEARCH_QUESTION_LENGTH}文字`}
          disabled={asking}
        />
        <Button type="submit" variant="contained" fullWidth disabled={asking || !question.trim()} className={styles.aiButton}>
          {asking ? '考えています…' : '質問する'}
        </Button>
      </form>
      {asking && <p role="status" className={styles.aiStatus}><CircularProgress size={20} aria-hidden /> 回答を用意しています…</p>}
      {askError && <ErrorAlert error={askError} role="alert" sx={{ mb: 0 }} onClose={() => setAskError(null)} />}
      {answer && <section className={styles.aiAnswer} aria-live="polite">
        <h3>{answer.status === 'answered' ? '回答（参考）' : '材料からは確認できませんでした'}</h3>
        <p>{answer.answer}</p>
        {answer.sources.length > 0 && <>
          <h4>出典</h4>
          <ul className={styles.aiSources}>
            {answer.sources.map((item, index) => {
              const href = safeSourceURL(item.url)
              return <li key={`${item.company_id}-${item.type}-${index}`}>
                {href
                  ? <MuiLink href={href} target="_blank" rel="noopener noreferrer">{item.title || item.type} <OpenInNew fontSize="inherit" /><span className={styles.srOnly}>（新しいタブ）</span></MuiLink>
                  : <span>{item.title || item.type}</span>}
                {(item.as_of || item.fetched_at) && <span className={styles.context}> {item.as_of || item.fetched_at}</span>}
              </li>
            })}
          </ul>
        </>}
      </section>}
    </div>
  </div>

  return <div className={styles.details}>
    <header className={styles.detailHeader}>
      <span className={styles.context}>選択中</span>
      <h2 id="company-details-title">{node.name}</h2>
      {closeButton}
    </header>
    <div className={styles.detailBody} role="region" aria-label="企業情報の本文" tabIndex={0}>
      <p className={styles.badges}>{companyTags(node).map((tag) => <span className={styles.tag} key={tag}>{tag}</span>)}<span className={styles.market}>{marketLabel(node)}</span></p>
      <section><h3>何をしている会社？</h3><p>{businessText(node)}</p>{node.industry && <p className={styles.context}>業種：{node.industry}</p>}</section>
      <section><h3>会社同士のつながり</h3>
        {(mode === 'capital' ? capital.length : business.length) === 0 && <p>この企業との詳しいつながりはまだ登録されていません。</p>}
        {mode === 'capital' ? (!showAllRelations ? capital.slice(0, 2) : capital).map((edge) => {
          const parent = map.nodes.find((company) => company.id === edge.parent_id)
          const child = map.nodes.find((company) => company.id === edge.child_id)
          const sourceURL = safeSourceURL(edge.source_url)
          const ratio = parent && ratioDisclosure(edge, { holder: parent.name, preferTitle: true })
          if (!parent || !child) return null
          const subsidiary = edge.relation_type === 'capital_subsidiary'
          return <div className={styles.relationship} key={edge.id}>
            {!subsidiary && <div className={styles.relationshipKind}>資本関係</div>}
            <ul className={styles.relationshipCompanies} role="list">
              {relationshipParty(parent, subsidiary ? '親会社' : undefined)}
              {relationshipParty(child, subsidiary ? '子会社' : undefined)}
            </ul>
            {edge.verification_status !== 'verified' && <p className={styles.unverified}>○ 根拠未確認</p>}
            {ratio && <p className={styles.ratio}>{ratio.text}</p>}
            <p>{relationDescription(edge)}</p>
            {edge.source_excerpt && <blockquote className={styles.evidenceExcerpt}>{edge.source_excerpt}</blockquote>}
            {sourceURL && <MuiLink href={sourceURL} target="_blank" rel="noopener noreferrer">出典: {sourceName(edge)}{edge.source_locator ? ` / ${edge.source_locator}` : ''}{formatAsOf(edge.source_as_of) ? `（${formatAsOf(edge.source_as_of)}）` : ''}</MuiLink>}
          </div>
        }) : (!showAllRelations ? business.slice(0, 2) : business).map((edge) => {
          const other = map.nodes.find((company) => company.id === (edge.from_id === node.id ? edge.to_id : edge.from_id))
          const sourceURL = safeSourceURL(edge.source_url)
          return <div className={styles.relationship} key={edge.id}>
            <div className={styles.relationshipKind}>{edge.relation_label || '取引・協力関係'}</div>
            <ul className={styles.relationshipCompanies} role="list">
              {relationshipParty(node)}
              {relationshipParty(other)}
            </ul>
            {edge.verification_status !== 'verified' && <p className={styles.unverified}>○ 根拠未確認</p>}
            <p>{relationDescription(edge)}</p>
            {edge.source_excerpt && <blockquote className={styles.evidenceExcerpt}>{edge.source_excerpt}</blockquote>}
            {sourceURL && <MuiLink href={sourceURL} target="_blank" rel="noopener noreferrer">出典: {sourceName(edge)}{edge.source_locator ? ` / ${edge.source_locator}` : ''}{formatAsOf(edge.source_as_of) ? `（${formatAsOf(edge.source_as_of)}）` : ''}</MuiLink>}
          </div>
        })}
        {(mode === 'capital' ? capital.length : business.length) > 2 && <Button fullWidth aria-expanded={showAllRelations} onClick={() => setShowAllRelations((value) => !value)}>{showAllRelations ? 'つながりを折りたたむ' : "残りのつながりを見る（" + ((mode === 'capital' ? capital.length : business.length) - 2) + '件）'}</Button>}
      </section>
      {node.id !== focus.id && <section className={styles.comparisonSection}>
        <Button
          variant="outlined"
          fullWidth
          className={styles.comparisonToggle}
          aria-expanded={showComparison}
          aria-controls={comparisonId}
          endIcon={<ExpandMore className={styles.comparisonChevron} aria-hidden />}
          onClick={() => setShowComparison((value) => !value)}
        >
          {showComparison ? '比較を閉じる' : '起点の企業と比較する'}
        </Button>
        <div
          id={comparisonId}
          role="region"
          aria-label="事業内容の比較"
          aria-hidden={!showComparison}
          inert={!showComparison}
          className={styles.comparisonDisclosure}
        >
          <div className={styles.comparisonOverflow}>
            <div className={styles.comparisonContent}>
              {error ? <Alert severity="error" role="alert" action={<Button onClick={() => setRetry((value) => value + 1)}>再試行</Button>}>
                比較情報を取得できませんでした。
              </Alert> : comparison ? [comparison.focus, comparison.selected].map((company) => <div className={styles.comparison} key={company.id}>
                <h4>{company.name}</h4>
                <p>{businessText(company)}</p>
              </div>) : <ListSkeleton rows={2} rowHeight={72} label="比較情報を読み込み中" />}
            </div>
          </div>
        </div>
      </section>}
      {source && <MuiLink href={source} target="_blank" rel="noopener noreferrer" className={styles.source}>情報の出典を開く <OpenInNew fontSize="small" /><span className={styles.srOnly}>（新しいタブ）</span></MuiLink>}
      {node.id !== focus.id && <Button variant="outlined" fullWidth onClick={() => onFocus(node.id)}>この企業からつながりを探す</Button>}
    </div>
    <footer className={styles.detailFooter}>
      <Button variant="outlined" fullWidth onClick={() => setAiOpen(true)} className={styles.aiButton}>
        AIに質問する
      </Button>
      <Button component={Link} href={`/company/${node.id}`} variant="contained" fullWidth >企業詳細を見る</Button>
    </footer>
  </div>
}

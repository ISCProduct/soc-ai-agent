'use client'

import { ErrorAlert } from '@/components/common/ErrorAlert'
import { FormEvent, useEffect, useId, useRef, useState } from 'react'
import Link from 'next/link'
import { Button, CircularProgress, Link as MuiLink, TextField } from '@mui/material'
import { Alert } from '@/components/common/Alert'
import OpenInNew from '@mui/icons-material/OpenInNew'
import { businessText, companyTags, fetchCorrelationCompare, marketLabel, type CorrelationCompare, type CorrelationMap, type CorrelationMode, type CorrelationNode } from '@/lib/company/correlation-map'
import { formatAsOf, ratioDisclosure, safeSourceURL, sourceName } from '@/lib/company/ratio-disclosure'
import { askResearchChat, MAX_RESEARCH_QUESTION_LENGTH, ResearchChatError, type ResearchChatAnswer } from '@/lib/company/research-chat'
import styles from './explorer.module.css'
import { ListSkeleton } from '@/components/common/ListSkeleton'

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
    <header className={`${styles.detailHeader} ${styles.aiHeader}`}>
      <div>
        <span className={styles.context}>{node.name}について</span>
        <h2 id="company-details-title" ref={aiHeading} tabIndex={-1}>企業研究AI</h2>
      </div>
      {/* 閉じるは詳細パネル自体を閉じ、カードへフォーカスを戻す（既存E2E・操作感） */}
      <Button variant="outlined" onClick={onClose}>閉じる</Button>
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
      <div><span className={styles.context}>選択中</span><h2 id="company-details-title">{node.name}</h2></div>
      <Button variant="outlined" onClick={onClose}>閉じる</Button>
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
          return <div className={styles.relationship} key={edge.id}>
            <p>{edge.verification_status === 'verified'
              ? (edge.relation_type === 'capital_subsidiary' ? `${child.name}は、${parent.name}の子会社として公開資料で確認されています。` : `${parent.name}と${child.name}の資本関係は公開資料で確認されています。`)
              : `${parent.name}と${child.name}の資本関係として登録されています（根拠未確認）。`}</p>
            {ratio && <p className={styles.ratio}>{ratio.text}</p>}
            <p>{edge.description_known && edge.description.trim() ? edge.description : '事業上の役割や協力内容はまだ登録されていません。'}</p>
            <p>{edge.verification_status === 'verified' ? '公開資料で確認済み' : '根拠未確認'}</p>
            {edge.source_excerpt && <blockquote className={styles.evidenceExcerpt}>{edge.source_excerpt}</blockquote>}
            {sourceURL && <MuiLink href={sourceURL} target="_blank" rel="noopener noreferrer">出典: {sourceName(edge)}{edge.source_locator ? ` / ${edge.source_locator}` : ''}{formatAsOf(edge.source_as_of) ? `（${formatAsOf(edge.source_as_of)}）` : ''}</MuiLink>}
          </div>
        }) : (!showAllRelations ? business.slice(0, 2) : business).map((edge) => {
          const other = map.nodes.find((company) => company.id === (edge.from_id === node.id ? edge.to_id : edge.from_id))
          const sourceURL = safeSourceURL(edge.source_url)
          return <div className={styles.relationship} key={edge.id}><p>{other?.name ?? '関連する企業'}との{edge.relation_label || '取引・協力関係'}{edge.verification_status === 'verified' ? '（公開資料で確認済み）' : '（根拠未確認）'}</p>
            <p>{edge.description_known && edge.description.trim() ? edge.description : '取引・協力内容はまだ登録されていません。'}</p>
            <p>{edge.verification_status === 'verified' ? '公開資料で確認済み' : '根拠未確認'}</p>
            {edge.source_excerpt && <blockquote className={styles.evidenceExcerpt}>{edge.source_excerpt}</blockquote>}
            {sourceURL && <MuiLink href={sourceURL} target="_blank" rel="noopener noreferrer">出典: {sourceName(edge)}{edge.source_locator ? ` / ${edge.source_locator}` : ''}{formatAsOf(edge.source_as_of) ? `（${formatAsOf(edge.source_as_of)}）` : ''}</MuiLink>}
          </div>
        })}
        {(mode === 'capital' ? capital.length : business.length) > 2 && <Button fullWidth aria-expanded={showAllRelations} onClick={() => setShowAllRelations((value) => !value)}>{showAllRelations ? 'つながりを折りたたむ' : "残りのつながりを見る（" + ((mode === 'capital' ? capital.length : business.length) - 2) + '件）'}</Button>}
      </section>
      {node.id !== focus.id && <section>{<Button fullWidth aria-expanded={showComparison} onClick={() => setShowComparison((value) => !value)}>起点の企業と比較する</Button>}
        {showComparison && <div>
        {error ? <Alert severity="info" role="alert" action={<Button onClick={() => setRetry((value) => value + 1)}>再試行</Button>}>比較情報を取得できませんでした。</Alert> : comparison ? <>
          {[comparison.focus, comparison.selected].map((company) => <div className={styles.comparison} key={company.id}><h4>{company.name}</h4><p>{businessText(company)}</p></div>)}
        </> : <ListSkeleton rows={2} rowHeight={72} label="比較情報を読み込み中" />}
        </div>}
      </section>}
      <details className={styles.hint}><summary>関係を読み解くヒント</summary>
        {mode === 'capital' ? <><p>子会社は、親会社が経営を支配する関係にある会社です。事業内容や仕事、働く条件は会社ごとに異なります。</p>
          <p>保有割合は、ある会社がもう一方の会社の株式や議決権をどれだけ持っているかを表します。資料によって議決権の割合と出資の割合があります。出典のある値だけを、いつ時点か・どの資料かと一緒に表示しています。割合だけでは、事業での役割や働き方までは分かりません。</p>
          <p className={styles.context}>親子の向きは登録情報にもとづく表示です。実際の関係は企業の公式情報でも確認してください。</p>
        </> : <p>取引・協力関係は、会社同士が仕事や事業でつながっていることを表します。親会社・子会社とは異なる関係です。</p>}
      </details>
      {source && <MuiLink href={source} target="_blank" rel="noopener noreferrer" className={styles.source}>情報の出典を開く <OpenInNew fontSize="small" /><span className={styles.srOnly}>（新しいタブ）</span></MuiLink>}
      {node.id !== focus.id && <Button variant="outlined" fullWidth onClick={() => onFocus(node.id)}>この企業からつながりを探す</Button>}
    </div>
    <footer className={styles.detailFooter}>
      <Button variant="outlined" fullWidth onClick={() => setAiOpen(true)} className={styles.aiButton}>
        AIに質問する
      </Button>
      <Button component={Link} href={`/company/${node.id}`} variant="contained" fullWidth>企業詳細を見る</Button>
    </footer>
  </div>
}

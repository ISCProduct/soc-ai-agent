/**
 * @jest-environment jsdom
 */
import fs from 'fs'
import path from 'path'
import { render, screen } from '@testing-library/react'
import InterviewTrendChart from '@/components/interview/InterviewTrendChart'
import type { InterviewTrendPoint } from '@/lib/interview'

// 横軸のテスト用に、recharts は受け取った値を見える形で出すだけの部品に置き換える
jest.mock('recharts', () => ({
  ResponsiveContainer: ({ children }: { children: React.ReactNode }) => <div>{children}</div>,
  LineChart: ({ data, children }: { data: Array<{ label: string }>; children: React.ReactNode }) => (
    <div data-testid="trend-chart" data-labels={JSON.stringify(data.map((d) => d.label))}>{children}</div>
  ),
  XAxis: ({ dataKey }: { dataKey: string }) => <div data-testid="trend-x-axis" data-key={dataKey} />,
  CartesianGrid: () => null,
  Legend: () => null,
  Line: () => null,
  Tooltip: () => null,
  YAxis: () => null,
}))

// 面接スコアは interview_report.go のプロンプトで「各スコアは0〜5の整数」と
// 定義されている。Y軸が 0〜10 のままだと満点でもグラフの中央にしか描かれず、
// 伸びているかどうかが読み取れない（#1225 で発見・修正）。
//
// recharts の描画結果からドメインを読むのは不安定なので、定義そのものを見る。
describe('InterviewTrendChart のY軸', () => {
  const src = fs.readFileSync(
    path.join(process.cwd(), 'components/interview/InterviewTrendChart.tsx'),
    'utf-8',
  )

  it('スコアの定義域 0〜5 に合わせている', () => {
    expect(src).toContain('domain={[0, 5]}')
  })

  it('0〜10 に戻っていない', () => {
    expect(src).not.toContain('domain={[0, 10]}')
  })

  it('5段階が読めるよう目盛りを明示している', () => {
    expect(src).toContain('ticks={[0, 1, 2, 3, 4, 5]}')
  })
})

// 教員側の詳細ダイアログでも同じグラフを使う（#1225）。
// 学生だけが推移を見られて教員は数値表、という状態を解消したもの。
describe('教員ダッシュボードからの利用', () => {
  const src = fs.readFileSync(
    path.join(process.cwd(), 'app/admin/dashboard/page-content.tsx'),
    'utf-8',
  )

  it('共有コンポーネントを参照している', () => {
    expect(src).toContain("import('@/components/interview/InterviewTrendChart')")
  })

  it('recharts を本体バンドルへ入れないため dynamic import している', () => {
    expect(src).toMatch(/dynamic\(\s*\(\)\s*=>\s*import\('@\/components\/interview\/InterviewTrendChart'\)/)
  })

  it('セッションを古い順に並べ替えてから描画する', () => {
    // detailSessions は新しい順で来る。そのまま渡すと時間が右から左へ進む
    expect(src).toContain('.reverse()')
  })
})

// 横軸は内部の ID ではなく日付（SOCAIAGENT-1017）。教員・管理の画面でも同じ部品を使う
describe('InterviewTrendChart の横軸', () => {
  const point = (session_id: number, created_at: string): InterviewTrendPoint => ({
    session_id,
    created_at,
    logic: 3,
    specificity: 3,
    ownership: 3,
    communication: 3,
    enthusiasm: 3,
  })

  it('日本時間の日付で出し、同じ日の練習には時刻を付ける。#ID は出さない', () => {
    render(
      <InterviewTrendChart
        points={[
          point(123, '2026-12-01T01:00:00Z'),
          point(124, '2026-12-01T05:30:00Z'),
          point(130, '2026-12-05T01:00:00Z'),
        ]}
      />,
    )
    expect(screen.getByTestId('trend-x-axis')).toHaveAttribute('data-key', 'label')
    const labels = JSON.parse(screen.getByTestId('trend-chart').getAttribute('data-labels') ?? '[]')
    expect(labels).toEqual(['12/1 10:00', '12/1 14:30', '12/5'])
    expect(labels.join(' ')).not.toContain('#')
  })
})

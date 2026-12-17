/** @jest-environment jsdom */
import { fireEvent, render, screen } from '@testing-library/react'
import { CompanyPicker, CORRELATION_OPTIONS_MAX_OFFSET } from '@/components/diagram/explorer/CompanyPicker'
import { fetchCompanyRelations } from '@/lib/company/data'

// SOCAIAGENT-962 のレビュー指摘: 起点候補 API は offset が上限（10000）を超えると 400 を返す。
// 画面のページ送りが上限の先へ進めると、押せるのに必ず失敗する「次へ」が残るので、上限で止めて絞り込みを案内する。

jest.mock('@/lib/company/data', () => ({ fetchCompanyRelations: jest.fn() }))

const TOTAL = 33013

// jsdom には Response が無いので、画面が使う ok・json だけを持つ応答を返す
function jsonResponse(body: unknown, status = 200): Response {
  return { ok: status >= 200 && status < 300, status, json: async () => body } as Response
}

function mockOptionsApi() {
  const offsets: number[] = []
  global.fetch = jest.fn(async (input: RequestInfo | URL) => {
    const url = new URL(String(input), 'http://localhost')
    const offset = Number(url.searchParams.get('offset'))
    offsets.push(offset)
    if (offset > CORRELATION_OPTIONS_MAX_OFFSET) return jsonResponse({}, 400)
    return jsonResponse({ companies: [{ id: offset + 1, name: `企業${offset + 1}` }], total: TOTAL })
  }) as typeof fetch
  return offsets
}

beforeEach(() => {
  jest.mocked(fetchCompanyRelations).mockResolvedValue([])
})

test('上限のページまでは進めて、その先の「次へ」は押せず、企業名での絞り込みを案内する', async () => {
  const offsets = mockOptionsApi()
  render(<CompanyPicker onSelect={jest.fn()} />)

  const lastPage = CORRELATION_OPTIONS_MAX_OFFSET / 50 + 1 // 201 ページ目（offset=10000）
  expect(await screen.findByText(`1 / ${lastPage}`)).toBeInTheDocument()
  for (let page = 2; page <= lastPage; page++) {
    fireEvent.click(screen.getByRole('button', { name: '次へ' }))
    // ページ番号はすぐ変わるので、そのページの企業が届くまで待つ
    await screen.findByText(`企業${(page - 1) * 50 + 1}`)
    expect(screen.getByText(`${page} / ${lastPage}`)).toBeInTheDocument()
  }

  expect(screen.getByText(`企業${CORRELATION_OPTIONS_MAX_OFFSET + 1}`)).toBeInTheDocument()
  expect(screen.queryByText('企業一覧を取得できませんでした。')).not.toBeInTheDocument()
  expect(screen.getByRole('button', { name: '次へ' })).toBeDisabled()
  expect(screen.getByRole('note')).toHaveTextContent('企業名で絞り込んで')
  expect(Math.max(...offsets)).toBe(CORRELATION_OPTIONS_MAX_OFFSET)
}, 60_000)

test('上限に届かない件数なら、案内を出さず最後のページまで今どおり進める', async () => {
  global.fetch = jest.fn(async () =>
    jsonResponse({ companies: [{ id: 1, name: '企業1' }], total: 120 })) as typeof fetch
  render(<CompanyPicker onSelect={jest.fn()} />)

  expect(await screen.findByText('1 / 3')).toBeInTheDocument()
  fireEvent.click(screen.getByRole('button', { name: '次へ' }))
  await screen.findByText('2 / 3')
  fireEvent.click(screen.getByRole('button', { name: '次へ' }))
  await screen.findByText('3 / 3')
  expect(screen.getByRole('button', { name: '次へ' })).toBeDisabled()
  expect(screen.queryByRole('note')).not.toBeInTheDocument()
})

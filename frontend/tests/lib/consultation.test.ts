import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { askTeacher, fetchStudentThread, fetchTeacherThread, replyAsStudent } from '@/lib/consultation'

jest.mock('@/lib/auth', () => ({ authService: { getUserFetchHeaders: () => ({}), getAdminFetchHeaders: () => ({}) } }))

const backend = resolve(__dirname, '../../../Backend/internal')
const controller = readFileSync(resolve(backend, 'controllers/consultation/controller.go'), 'utf8')
const service = readFileSync(resolve(backend, 'services/teacher/consultation_service.go'), 'utf8')

describe('相談 API の利用者向けエラー', () => {
  const originalFetch = global.fetch
  afterEach(() => { global.fetch = originalFetch })

  it.each([
    [400, 'メッセージを入力してください', service, () => askTeacher('')],
    [400, 'メッセージは1000文字以内にしてください', service, () => replyAsStudent(1, 'あ'.repeat(1001))],
    [429, '先生がまだ答えていない質問が5件あります。返事が届いてから、新しく質問してください', service, () => askTeacher('質問です')],
    [400, '学校が登録されていないため、先生に質問を送れません。プロフィールで学校を設定してください', controller, () => askTeacher('質問です')],
    [404, '相談が見つかりません', controller, () => fetchStudentThread(1)],
  ] as const)('Backend が返す HTTP %i の理由「%s」を残す', async (status, message, source, request) => {
    expect(source.includes(`"${message}"`)).toBe(true)
    global.fetch = jest.fn(async () => Response.json({ error: message }, { status }))
    await expect(request()).rejects.toMatchObject({ name: 'UserFacingApiError', message, status })
  })

  it.each([{ error: '内部メッセージ' }, null])('404で既知の理由を読み取れなければ共通文言とステータスを返す', async (body) => {
    global.fetch = jest.fn(async () => Response.json(body, { status: 404 }))
    await expect(fetchStudentThread(1)).rejects.toMatchObject({ message: '相談を読み込めませんでした', status: 404 })
  })

  it('教員側の詳細が404なら担当校の案内を残す', async () => {
    global.fetch = jest.fn(async () => Response.json({ error: '相談が見つかりません' }, { status: 404 }))
    await expect(fetchTeacherThread(1)).rejects.toMatchObject({
      message: '相談が見つかりません（担当校以外の学生の相談は開けません）', status: 404,
    })
  })
})

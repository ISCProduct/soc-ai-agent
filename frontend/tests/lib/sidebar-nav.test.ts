import { readdirSync, readFileSync } from 'fs'
import { join, sep } from 'path'
import {
  BOTTOM_NAV_HEIGHT,
  getStudentHeaderKind,
  isCurrentNavExclusive,
  SIDEBAR_ADMIN_NAV,
  SIDEBAR_NAV_ITEMS,
  shouldShowStudentBottomNav,
  STUDENT_BOTTOM_NAV_ITEMS,
} from '@/lib/sidebar-nav'

describe('sidebar-nav', () => {
  it('主要ナビは絶対パスで定義されている', () => {
    expect(SIDEBAR_NAV_ITEMS.length).toBeGreaterThanOrEqual(5)
    for (const item of SIDEBAR_NAV_ITEMS) {
      expect(item.href.startsWith('/')).toBe(true)
      expect(item.label.length).toBeGreaterThan(0)
    }
  })

  it('面接・相関図・プロフィールへのリンクを含む', () => {
    const hrefs = SIDEBAR_NAV_ITEMS.map((i) => i.href)
    expect(hrefs).toContain('/interview')
    expect(hrefs).toContain('/correlation-diagram')
    expect(hrefs).toContain('/profile')
  })

  it('選考管理・面接履歴（Bottom nav に無い主要機能）へのリンクを含む（#1011）', () => {
    const hrefs = SIDEBAR_NAV_ITEMS.map((i) => i.href)
    expect(hrefs).toContain('/applications')
    expect(hrefs).toContain('/favorites')
    expect(hrefs).toContain('/interview/history')
    expect(hrefs).toContain('/scout')
  })

  it('Bottom nav の高さ相当の余白定義を持つ', () => {
    expect(BOTTOM_NAV_HEIGHT).toContain('56px')
  })

  it('管理者ナビは /admin', () => {
    expect(SIDEBAR_ADMIN_NAV.href).toBe('/admin')
  })

  it('モバイル下ナビは5件でログインでは出さない', () => {
    expect(STUDENT_BOTTOM_NAV_ITEMS).toHaveLength(5)
    expect(shouldShowStudentBottomNav('/login')).toBe(false)
    expect(shouldShowStudentBottomNav('/company-portal/sign-in')).toBe(false)
    expect(shouldShowStudentBottomNav('/admin/costs')).toBe(false)
    expect(shouldShowStudentBottomNav('/')).toBe(true)
    expect(shouldShowStudentBottomNav('/interview/history')).toBe(true)
  })

  describe('isCurrentNavExclusive（#403: /interview と /interview/history の重なり対策）', () => {
    const hrefs = SIDEBAR_NAV_ITEMS.map((i) => i.href)

    it('前方一致が重ならないときは isCurrentNav と同じ', () => {
      expect(isCurrentNavExclusive('/resume', '/resume', hrefs)).toBe(true)
      expect(isCurrentNavExclusive('/resume/edit', '/resume', hrefs)).toBe(true)
      expect(isCurrentNavExclusive('/schedule', '/resume', hrefs)).toBe(false)
    })

    it('/interview/history では /interview 側を現在地にしない', () => {
      expect(isCurrentNavExclusive('/interview/history', '/interview', hrefs)).toBe(false)
      expect(isCurrentNavExclusive('/interview/history', '/interview/history', hrefs)).toBe(true)
    })

    it('/interview 配下（履歴以外）では /interview 側を現在地にする', () => {
      expect(isCurrentNavExclusive('/interview/session/1', '/interview', hrefs)).toBe(true)
      expect(isCurrentNavExclusive('/interview', '/interview', hrefs)).toBe(true)
    })
  })

  describe('学生画面の上部の帯（SOCAIAGENT-851）', () => {
    it.each([
      ['/', 'mobile-page'],
      ['/correlation-diagram', 'mobile-page'],
      ['/schedule', 'page'],
      ['/applications', 'shared'],
      ['/interview/history', 'shared'],
      ['/login', 'hidden'],
    ] as const)('%s は %s', (pathname, kind) => {
      expect(getStudentHeaderKind(pathname)).toBe(kind)
    })

    // 帯（56px）は本文の流れに入るので、100vh の画面は中身が短くても縦にはみ出す。
    // 帯のある画面では var(--student-content-height, 100dvh) を使う。
    it('帯が出る画面の部品は、高さに 100vh を使わない', () => {
      const appDir = join(__dirname, '../../app')
      // 面接の通話画面は、表示中は帯を出さない（useInterviewSessionActive）
      const exempt = new Set(['interview/components/SessionScreen.tsx'])
      const files = (readdirSync(appDir, { recursive: true }) as string[])
        .filter((f) => /\.tsx?$/.test(f))
        .map((f) => f.split(sep).join('/'))
      const offenders = files.filter((file) => {
        if (exempt.has(file)) return false
        // components/ や hooks/ の下の部品は、その手前までのパスの画面で使われる
        const segments = file.split('/').slice(0, -1)
        const end = segments.findIndex((s) => ['components', 'hooks'].includes(s))
        const route = '/' + (end === -1 ? segments : segments.slice(0, end)).map((s) => s.replace(/^\[.*\]$/, '1')).join('/')
        if (getStudentHeaderKind(route) !== 'shared') return false
        return /['"]100vh['"]/.test(readFileSync(join(appDir, file), 'utf8'))
      })
      expect(offenders).toEqual([])
    })
  })
})

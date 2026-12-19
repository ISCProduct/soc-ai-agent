import { createTranslator } from '@/lib/i18n'

// 表示名は辞書（messages/ja.json の nav）が正本（SOCAIAGENT-595）。
const t = createTranslator('nav')

/**
 * 分析サイドバーの固定ナビ項目。
 * next/link で prefetch するため href を一元管理する。
 */
export const SIDEBAR_NAV_ITEMS = [
  { href: '/correlation-diagram', label: t('sidebar.correlationDiagram') },
  { href: '/chat-history', label: t('sidebar.chatHistory') },
  { href: '/resume', label: t('sidebar.resume') },
  { href: '/assessments', label: t('sidebar.personalityAssessment') },
  { href: '/ability-assessments', label: t('sidebar.abilityAssessment') },
  { href: '/interview', label: t('sidebar.interview') },
  { href: '/interview/history', label: t('sidebar.interviewHistory') },
  { href: '/es-rewrite', label: t('sidebar.esRewrite') },
  { href: '/schedule', label: t('sidebar.schedule') },
  { href: '/favorites', label: t('sidebar.favorites') },
  { href: '/applications', label: t('sidebar.applications') },
  // 卒業生の進路実績（#2032）。ほかに入口が無いので共通メニューから行けるようにする
  { href: '/graduate-outcomes', label: t('sidebar.graduateOutcomes') },
  // 企業を探す（SOCAIAGENT-612）。推薦とは別に、自分の条件で探す入口
  { href: '/companies', label: t('sidebar.companySearch') },
  { href: '/scout', label: t('sidebar.scout') },
  { href: '/profile', label: t('sidebar.profile') },
] as const

/**
 * ホーム（相談中心）のサイドバーの構成。Figma「改善G／相談中心」のサイドバー（ノード 37:340）の並び。
 * 表示名は辞書が正本。href は SIDEBAR_NAV_ITEMS と同じ行き先で、取りこぼしが無いことをテストで確かめている。
 */
export const HOME_SIDEBAR_TOP = [
  { href: '/', label: t('sidebar.home') },
  { href: '/results', label: t('home.results') },
] as const

/** 「自己分析」の進捗の下に並ぶ項目。 */
export const HOME_SIDEBAR_ANALYSIS = [
  { href: '/correlation-diagram', label: t('sidebar.correlationDiagram') },
  { href: '/chat-history', label: t('sidebar.chatHistory') },
] as const

export const HOME_SIDEBAR_GROUPS = [
  {
    heading: t('groups.prepare'),
    items: [
      { href: '/resume', label: t('sidebar.resume') },
      { href: '/es-rewrite', label: t('sidebar.esRewrite') },
      { href: '/assessments', label: t('sidebar.personalityAssessment') },
      { href: '/ability-assessments', label: t('sidebar.abilityAssessment') },
      { href: '/interview', label: t('sidebar.interview') },
      { href: '/interview/history', label: t('sidebar.interviewHistory') },
    ],
  },
  {
    heading: t('groups.proceed'),
    items: [
      { href: '/schedule', label: t('sidebar.schedule') },
      { href: '/favorites', label: t('sidebar.favorites') },
      { href: '/applications', label: t('sidebar.applications') },
      { href: '/graduate-outcomes', label: t('sidebar.graduateOutcomes') },
      { href: '/companies', label: t('sidebar.companySearch') },
      { href: '/scout', label: t('sidebar.scout') },
    ],
  },
] as const

/** サイドバーの一番下の項目。 */
export const HOME_SIDEBAR_FOOTER = { href: '/profile', label: t('sidebar.profile') } as const

export const SIDEBAR_ADMIN_NAV = {
  href: '/admin',
  label: t('admin'),
} as const

export const STUDENT_BOTTOM_NAV_ITEMS = [
  { href: '/', label: t('bottom.diagnosis') },
  { href: '/results', label: t('bottom.results') },
  { href: '/interview', label: t('bottom.interview') },
  { href: '/resume', label: t('bottom.resume') },
  // 行き先の見出し（プロフィール）と名前を揃える（#1576）。
  { href: '/profile', label: t('bottom.profile') },
] as const

/**
 * ホーム以外の画面のメニュー先頭に置く項目（#1576）。
 * SIDEBAR_NAV_ITEMS はホームのサイドバーと共用で、ホーム自身と結果画面を含まない。
 * そのままだと PC で /schedule などからホームにもマッチング結果にも戻れなかった。
 */
export const GLOBAL_NAV_HOME_ITEMS = [
  { href: '/', label: t('home.home') },
  { href: '/results', label: t('home.results') },
] as const

/** 今いる画面がナビ項目に当たるか。/ は完全一致、それ以外は配下も含める。 */
export function isCurrentNav(pathname: string, href: string): boolean {
  return href === '/' ? pathname === '/' : pathname === href || pathname.startsWith(`${href}/`)
}

/**
 * `allHrefs` の中に前方一致が重なる項目があるとき（例: /interview と /interview/history）、
 * 最も長く一致する項目だけを現在地とする。GlobalNavMenu / HomeSidebar で共通利用（#403）。
 */
export function isCurrentNavExclusive(pathname: string, href: string, allHrefs: readonly string[]): boolean {
  return isCurrentNav(pathname, href) && !allHrefs.some((o) => o.length > href.length && isCurrentNav(pathname, o))
}

const HIDE_BOTTOM_NAV = [
  '/login',
  '/forgot-password',
  '/reset-password',
  '/register',
  '/verify-email',
  '/verify-registration',
  '/auth',
  '/error',
  '/company-entry',
  '/company-portal',
  '/admin',
  '/onboarding',
]

export function shouldShowStudentBottomNav(pathname: string): boolean {
  return !HIDE_BOTTOM_NAV.some((p) => pathname === p || pathname.startsWith(`${p}/`))
}

/**
 * ログイン不要の公開画面。訪問者の多くは未ログインなので、ログインの有無が分かるまで上部の帯の場所を取らない
 * （先に取ると、未ログインの訪問者には表示直後に帯が出て消え、本文が跳ねる）。
 */
export function isPublicStudentPage(pathname: string): boolean {
  return pathname === '/privacy' || pathname === '/contact'
}

/**
 * ホームと企業相関図はモバイル用のヘッダーを持つ。PCではベルを右上に固定表示する。
 * 選考スケジュールは戻る操作とベルを同じ行に置くため、全幅でページ内のヘッダーを使う。
 */
export function getStudentHeaderKind(pathname: string): 'hidden' | 'mobile-page' | 'page' | 'shared' {
  if (!shouldShowStudentBottomNav(pathname)) return 'hidden'
  if (pathname === '/' || pathname === '/correlation-diagram') return 'mobile-page'
  if (pathname === '/schedule') return 'page'
  return 'shared'
}

export const STUDENT_NAV_HEADER_HEIGHT = 56

/** モバイルの Bottom nav（固定表示）の実高さ相当。スクロール末尾の余白確保に使う。 */
export const BOTTOM_NAV_HEIGHT = 'calc(56px + env(safe-area-inset-bottom))'

/**
 * 画面下に固定表示するものの sx。Bottom nav の上へ逃がす（#1570）。
 *
 * MUI の Snackbar は下から 24px に出るので、56px の Bottom nav と重なって
 * 読めない・押せない。画面ごとに数字を書くと必ずどこかで取りこぼすため、
 * ここに集約する。md 以上は Bottom nav が出ないので既定へ戻す。
 */
export const ABOVE_BOTTOM_NAV_SX = {
  bottom: { xs: `calc(${BOTTOM_NAV_HEIGHT} + 16px)`, md: 24 },
} as const

/**
 * 保存・送信の結果を知らせる Snackbar の表示時間（ミリ秒）。画面ごとに 3000・4000・5000 とばらばらだったので揃える（#2222）。
 * 読み終える前に消えないよう、使っていた中で一番長い値にした。
 */
export const SNACKBAR_AUTO_HIDE_MS = 5000

import { Box } from '@mui/material'
import { LandingHeader } from './LandingHeader'
import { LandingFooter } from './LandingFooter'
import { HeroSection } from './sections/HeroSection'
import { IssueSection } from './sections/IssueSection'
import { WalkthroughSection } from './sections/WalkthroughSection'
import { SchoolSection } from './sections/SchoolSection'
import { SolutionSection } from './sections/SolutionSection'
import { EntrancesSection } from './sections/EntrancesSection'
import { FaqSection } from './sections/FaqSection'
import { ClosingSection } from './sections/ClosingSection'
import { LP } from './tokens'

/**
 * 未ログインの訪問者に出す公開ランディングページ（#1653）。
 *
 * 以前は `/` が認証必須で、未ログインは即 `/login` へ飛ばされていた。
 * 製品の説明は `/login` の1行だけで、展示会のQRから来た来場者は
 * いきなりログインフォームを見ることになっていた。
 *
 * **このコンポーネントはAPIを呼ばない。** 本番は展示会運用で `desired=0` から
 * 起動するため、Backend の起動を待たずに表示できる必要がある（受け入れ条件6）。
 * Server Component のまま保つこと。モーションもCSSだけで出している。
 *
 * リンクに `component={Link}` を使わないこと。MUI の Button は Client Component で、
 * Server Component から関数を渡すと RSC の境界を越えられず
 * 「Functions cannot be passed directly to Client Components」で描画ごと落ちる。
 * ビルドも型検査も通り、落ちるのは実行時。`href` だけ渡せばアンカーになる。
 *
 * ## 構成
 *
 * LPの定石に沿う。「できることの一覧」だけの索引ページにしない。
 *   FV → 課題提起 → 解決策（課題と対応させる） → 3者の入口 → FAQ → クロージング
 *
 * 各節は sections/ の部品に分けている（SOCAIAGENT-543）。節の見出しの形と主操作のボタンの見た目は sections/LandingSection。
 *
 * ## 見た目
 *
 * SaaS の LP で最も使い回されている形を避ける。具体的には使わないもの:
 * 濃紺の地＋青い放射グラデの発光／同じ角丸・同じ影の白カードの反復／
 * ALL-CAPS の英字ラベル（ISSUE / SOLUTION）／角丸四角に入れたアイコン／
 * ブラウザのクローム付きモックアップ。どれも題材を説明しない。
 *
 * 代わりに題材の語彙を使う。ES の原稿用紙のマス目を地紋にし、節は漢数字で送り、
 * 見出しのラベルは縦組みで置く（md 以上）。日本の就職活動にしか無い形で、
 * 汎用テンプレートからは出てこない。
 *
 * 角丸は使わない。罫と余白で構造を作る。色は墨・紙・朱＋操作の青だけ。
 *
 * ## 数字について
 *
 * **持っていない数字は書かない。** 導入校数・内定率・満足度は計測していないので
 * 載せない。導入事例もまだ無いのでセクション自体を置いていない。
 */
export function LandingContent() {
  return (
    <Box sx={{ bgcolor: LP.paper, color: LP.ink }}>
      <LandingHeader />

      <Box component="main" id="top">
        <HeroSection />
        <IssueSection />
        <WalkthroughSection />
        <SchoolSection />
        <SolutionSection />
        <EntrancesSection />
        <FaqSection />
        <ClosingSection />
      </Box>

      <LandingFooter />
    </Box>
  )
}

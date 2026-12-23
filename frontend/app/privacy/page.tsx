import NextLink from 'next/link'
import { Box, Container, Typography, Divider } from '@mui/material'
import { BackButton } from '@/components/common/BackButton'
import { loadTermsResource } from '@/lib/terms-server'

export const dynamic = 'force-dynamic'

export default async function PrivacyPage() {
  const current = await loadTermsResource('current')
  const version = typeof current?.privacy_version === 'string' ? current.privacy_version : null
  return (
    <Container maxWidth="md" sx={{ py: 6 }}>
      <BackButton />

      <Typography variant="h4" component="h1" fontWeight="bold" gutterBottom>
        プライバシーポリシー
      </Typography>
      {version && (
        <Typography variant="body2" color="text.secondary" gutterBottom>
          最終更新日 <time dateTime={version}>{version}</time>
        </Typography>
      )}
      <Divider sx={{ my: 3 }} />

      <Box sx={{ '& h2': { mt: 4, mb: 1 }, '& h3': { mt: 2, mb: 1 }, '& p': { mb: 2 }, lineHeight: 1.8 }}>
        <Typography variant="h6" component="h2" fontWeight="bold">
          1. 収集する情報
        </Typography>
        <Typography variant="body1">当サービスは、以下の個人情報を収集します。</Typography>
        <Typography variant="body1" component="ul" sx={{ pl: 3 }}>
          <li>氏名・メールアドレス（アカウント登録時）</li>
          <li>チャットの会話内容（就職軸の分析に使用）</li>
          <li>職務経歴書・履歴書（アップロードされた場合）</li>
          <li>面接練習の録画動画・音声（セッション中に収録）</li>
          <li>企業マッチングスコア（算出された分析結果）</li>
        </Typography>

        <Typography variant="h6" component="h2" fontWeight="bold">
          2. 情報の利用目的
        </Typography>
        <Typography variant="body1">収集した情報は以下の目的にのみ使用します。</Typography>
        <Typography variant="body1" component="ul" sx={{ pl: 3 }}>
          <li>就職軸の分析・企業マッチング機能の提供</li>
          <li>面接練習のフィードバック生成</li>
          <li>本人が共有に同意した履歴書PDFを、応募先または承諾したスカウトの企業へ提供</li>
          <li>同意いただいた場合に限り、面接の記録（発話・スコア・録画した動画）を面接の採点モデルの学習に使用（プロフィールの設定でいつでも変更できます）</li>
          <li>サービスの改善・不具合対応</li>
          <li>利用状況の集計（個人を特定しない統計情報として）</li>
        </Typography>

        <Typography variant="h6" component="h2" fontWeight="bold">
          3. 第三者への提供
        </Typography>
        <Typography variant="body1">
          収集した個人情報を、以下の場合を除き第三者に提供しません。
        </Typography>
        <Typography variant="body1" component="ul" sx={{ pl: 3 }}>
          <li>法令に基づく場合</li>
          <li>ユーザー本人の同意がある場合</li>
          <li>機能の提供のため、生成AI・音声認識・音声合成を行う外部の事業者へ、処理を委託する場合（下記）</li>
        </Typography>
        <Typography variant="body1">
          チャット・面接・ES・職務経歴書の文章は、氏名・メールアドレス・電話番号・住所・生年月日などの個人を特定できる情報を、送信前に伏字にしたうえで、外部のAI事業者へ送って処理します。伏字にできない場合は送信しません。
          面接の音声は、文字起こしのために外部のAI事業者へ送信します。音声は伏字にできないため、面接中にお名前や連絡先を話された場合、その内容が送信先に渡ります。
        </Typography>
        <Typography variant="body1">
          画面の不具合の検知・修正のため、エラーの種類、発生箇所、ブラウザの種類などの診断情報を外部サービス「Sentry」に送信します。送信前に、エラーのメッセージや入力内容、氏名・連絡先、ユーザーを識別する情報を取り除きます。
        </Typography>
        <Typography variant="body1" color="error.main" fontWeight="bold">
          ※ 面接動画やAI添削の結果は、当サービス内で利用します。
        </Typography>

        <Typography variant="body1">
          履歴書PDFは、応募またはスカウト承諾時に本人が版を選んで共有に同意した場合に、その企業だけに提供します。共有は任意です。選考が終了した場合やスカウトを辞退した場合、または選考管理から共有を取り消した場合は、企業は該当する共有から履歴書を開けなくなります。
        </Typography>

        <Typography variant="h6" component="h2" fontWeight="bold">
          4. データの保持期間
        </Typography>
        <Typography variant="body1">
          アカウントが有効な期間中、データを保持します。退会後は即座にログイン・閲覧ができなくなり、12ヶ月後にすべてのデータを完全削除します。
          面接動画を残す期間は学校が選びます（30日、90日、180日、または期限なし）。選んでいない学校は90日です。その日数を過ぎた録画は削除します。退会した場合の録画は、この期限とは別に、退会後12ヶ月で削除します。この仕組みを公開してから30日間は、それ以前から残っている録画をすぐには削除しません。
        </Typography>

        <Typography variant="h6" component="h2" fontWeight="bold">
          5. ユーザーの権利（個人情報保護法第28条）
        </Typography>
        <Typography variant="body1">ユーザーはいつでも以下の権利を行使できます。</Typography>
        <Typography variant="body1" component="ul" sx={{ pl: 3 }}>
          <li>保有する個人データの開示請求</li>
          <li>個人データの訂正・追加・削除請求</li>
          <li>アカウントの退会（プロフィールページから実行可能。保持期間後に完全削除）</li>
        </Typography>

        <Typography variant="h6" component="h2" fontWeight="bold">
          6. セキュリティ
        </Typography>
        <Typography variant="body1">
          個人情報は暗号化して保存・転送します。パスワードはハッシュ化して保管し、平文では保存しません。
        </Typography>

        <Typography variant="h6" component="h2" fontWeight="bold">
          7. お問い合わせ
        </Typography>
        <Typography variant="body1">
          プライバシーに関するお問い合わせ（個人データの開示請求・削除依頼を含む）は、
          <NextLink href="/contact" style={{ color: 'inherit', textDecoration: 'underline' }}>
            お問い合わせフォーム
          </NextLink>
          よりご連絡ください。ログインしていなくても送信できます。
        </Typography>

        <Typography variant="h6" component="h2" fontWeight="bold">
          8. Google のユーザーデータの取り扱い
        </Typography>
        <Typography variant="body1">
          当サービスは、Google アカウントでのログインと、Google カレンダーとの連携（任意）のために、Google の API を通じて情報を受け取ります。
        </Typography>

        <Typography variant="subtitle1" component="h3" fontWeight="bold">
          取得するデータ
        </Typography>
        <Typography variant="body1" component="ul" sx={{ pl: 3 }}>
          <li>Google アカウントでログインした場合: メールアドレス、氏名、プロフィール画像の URL、Google アカウントの利用者 ID</li>
          <li>学生が Google カレンダーを連携した場合: 予定を作成・更新・削除するための認可情報（トークン）と、当サービスが作成した予定の ID。カレンダーにあるほかの予定の内容は読み取りません。</li>
          <li>企業の面接官が Google カレンダーを連携した場合: 予定の作成と空き時間の確認のための認可情報（トークン）、空き時間の情報（予定が入っている時間帯だけで、予定の件名や内容は受け取りません）、当サービスが作成した面接の予定の ID と Google Meet の参加リンク</li>
        </Typography>

        <Typography variant="subtitle1" component="h3" fontWeight="bold">
          利用目的
        </Typography>
        <Typography variant="body1" component="ul" sx={{ pl: 3 }}>
          <li>ログインで受け取った情報: アカウントの作成とログイン、メールアドレスのドメインによる所属する学校の判別、画面での氏名・プロフィール画像の表示</li>
          <li>学生のカレンダー連携: 当サービスに登録した選考の予定（企業名・選考の段階・日時など）を、ご本人の Google カレンダーに追加・更新・削除するため</li>
          <li>面接官のカレンダー連携: 面接官の空き時間から面接日程の候補を作り、学生が選んだ日時の面接の予定（Google Meet 付き）を面接官のカレンダーに作成するため。ほかの面接官は出席者として招待し、Meet の参加リンクは面接の参加先として応募した学生に表示します。</li>
        </Typography>

        <Typography variant="subtitle1" component="h3" fontWeight="bold">
          保存と削除
        </Typography>
        <Typography variant="body1">
          カレンダー連携のトークンは暗号化して保存します。空き時間の情報は候補を作るときに Google から取得するだけで保存せず、作った候補の日時を保存します。
          連携は、学生はプロフィール画面から、面接官は企業ポータルの設定画面から、いつでも解除できます。解除するとトークンを直ちに削除します（それまでに作成したカレンダーの予定は、カレンダーに残ります）。
        </Typography>
        <Typography variant="body1">
          退会した場合、Google アカウントとの紐付け（利用者 ID）とメールアドレスは退会時に消去し、そのほかの情報（氏名・プロフィール画像の URL・カレンダー連携のトークンなど）は「4. データの保持期間」のとおり退会後12ヶ月で削除します。
          すぐに当サービスからのアクセスを止めたい場合は、退会の前に連携を解除するか、Google アカウントの設定（
          <a href="https://myaccount.google.com/connections" target="_blank" rel="noopener noreferrer" style={{ color: 'inherit', textDecoration: 'underline' }}>
            サードパーティ製のアプリとサービス
          </a>
          ）から当サービスへのアクセスを取り消してください。
        </Typography>

        <Typography variant="subtitle1" component="h3" fontWeight="bold">
          第三者への提供と AI への送信
        </Typography>
        <Typography variant="body1" component="ul" sx={{ pl: 3 }}>
          <li>Google から受け取ったデータを販売せず、広告（ターゲティング広告を含む）にも使いません。</li>
          <li>Google から受け取ったデータを外部の生成 AI 事業者へ送信せず、AI モデルの学習にも使いません。チャットや面接の文章を外部の AI 事業者へ送る際、氏名・メールアドレスは、文章の中からそれらを見つけて伏字にするための照合に使うだけで、送信はしません。</li>
          <li>機能の提供に必要な範囲（上記の、候補の日時や Meet の参加リンクを応募した学生に表示することなど）、法令に基づく場合、ご本人の同意がある場合を除き、第三者に提供しません。</li>
          <li>カレンダーから受け取ったデータ（空き時間・予定の ID・Meet の参加リンク）を、当サービスの担当者が読むことはありません。ただし、ご本人の同意がある場合、不正利用の調査などセキュリティ上必要な場合、法令に従うために必要な場合は除きます。</li>
        </Typography>

        <Typography variant="subtitle1" component="h3" fontWeight="bold">
          Google API Services User Data Policy の遵守
        </Typography>
        <Typography variant="body1">
          当サービスが Google の API から受け取った情報の利用と、ほかのアプリへの転送は、Limited Use（利用の制限）の要件を含む
          <a href="https://developers.google.com/terms/api-services-user-data-policy" target="_blank" rel="noopener noreferrer" style={{ color: 'inherit', textDecoration: 'underline' }}>
            Google API Services User Data Policy
          </a>
          に従います。
        </Typography>
        <Typography variant="body1" lang="en">
          Shukatsu AI (就活AI)&apos;s use and transfer to any other app of information received from Google APIs will adhere to the Google API Services User Data Policy, including the Limited Use requirements.
        </Typography>
      </Box>
    </Container>
  )
}

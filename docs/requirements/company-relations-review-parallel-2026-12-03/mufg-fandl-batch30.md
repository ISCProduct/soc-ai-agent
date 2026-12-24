# MUFGファイナンス＆リーシング parent_id=180 残存行レビュー

- 調査日: 2026-12-04（ローカル `app_db` と公開公式資料を確認）
- 対象: `company_relations.parent_id = 180` の有効・未削除 13 行。DB は読み取りのみで、変更していない。
- 180: MUFGファイナンス＆リーシング株式会社。報告の「比率」は公式資料に明記された持株・議決権比率。資本比率と議決権比率が異なる場合は注記した。
- 判定: `capital_subsidiary` は直接支配関係の子会社、`capital_affiliate` は少数持分の関連会社/JVとして提案。`parent_id` は直接の出資者、`child_id` は出資先とする。
- 下表にないフィールドは変更提案なし。row 1240 は `is_active=0` とする提案であり、DB上で実行していない。

## 対象行と推奨する値

| row ID | 現在の child ID / 会社名 | 現在値 | 提案値（`parent_id → child_id`; relation_type; ratio） | 根拠・判定 |
|---:|---|---|---|---|
| 1240 | 109 三菱UFJフィナンシャル・グループ株式会社 | 180→109; subsidiary; 100 | `is_active=0`（relation_type / ratio を直接持分として修正するのではなく無効化） | MUFGの2026年株主総会資料は、MUFGが有する「子会社等」議決権比率38.85%とする。MFL公式は三菱UFJ銀行を株主として列挙し、MUFGの2022年増資発表は連結比率と銀行の個別比率を区別している。直接株主の辺は row 1310 に集約する。 |
| 1257 | 765 MUFG F&Lソリューションズ株式会社 | 180→765; subsidiary; 100 | 180→765; `capital_subsidiary`; 100 | 公式会社概要がMFL 100%株主、2022年8月から100%子会社と記載。 |
| 1271 | 772 PT MUFG Finance and Leasing Indonesia | 180→772; subsidiary; 100 | 180→772; `capital_subsidiary`; **85** | 2026年2月の増資・旧株主持分取得後の株主構成はMFL 85%、他2者計15%。2026年7月改称。 |
| 1281 | 777 MUFG F&L (Thailand) Co., Ltd. | 180→777; subsidiary; 100 | 180→777; **`capital_affiliate`; 49** | 公式株主内訳でMFL 49%。他に4社が出資。子会社ではない。 |
| 1289 | 782 MUFG Finance and Leasing Philippines, Inc. | 180→782; subsidiary; 100 | 180→782; `capital_subsidiary`; **60** | 公式会社概要はMFL 60%、MUFG F&L Holding Philippines 40%。MFL引受優先株100%の記載もある。普通株持分は60%のため100%は誤り。Holding Philippines はローカル `companies` に見つからず、40%の直接株主辺は現状表現できない。 |
| 1297 | 786 東銀融資租賃（天津）有限公司 | 180→786; subsidiary; 100 | 180→786; `capital_subsidiary`; 100 | 公式会社概要でMFL 100%。 |
| 1302 | 790 東銀利市商業保理（上海）有限公司 | 180→790; subsidiary; 100 | **786→790; `capital_subsidiary`; ratio未確認** | MFL公式は同社を天津会社の子会社として記載し、天津会社をMFL 100%とするが、上海会社への直接出資比率は掲載していない。親はMFLではなく天津会社。100%を裏付ける公開公式資料は確認できず比率未確定。 |
| 1305 | 795 MUFG F&L Mexico, S.A.DE C.V. | 180→795; subsidiary; 100 | 180→795; `capital_subsidiary`; **99.9** | MFL公式メキシコ会社概要が直接株主MFL 99.9%。 |
| 1307 | 796 MUFG Finance and Leasing Mexico, S.A.DE C.V., SOFOM, E.N.R. | 180→796; subsidiary; 100 | **795→796; `capital_subsidiary`; 99.9** | MFL公式が直接の親をMUFG F&L Mexico（ID 795）、同社持分99.9%と記載。MFL本体からの直接辺ではない。 |
| 1309 | 798 Komatsu BOTL Finance CIS, LLC | 180→798; subsidiary; 100 | 180→798; **`capital_affiliate`; 40** | MFL公式株主内訳はKomatsu CIS 60%、MFL 40%。明確なJVで子会社ではない。 |
| 1310 | 44 三菱UFJ銀行 | 180→44; affiliate; ratio NULL; 「資本業務提携契約」 | **44→180; `capital_affiliate`; 現行比率未確定（最後に確認できた公表値22.3%）** | 2022年のMFL公式増資資料は銀行個別持分を増資後22.3%、MUFG連結持分27.7%と区別。調査時点の個別持分を示す新しい公式資料は見つからず、22.3%を現行値として確定できない。 |
| 1311 | 379 農林中央金庫 | 180→379; affiliate; ratio NULL; 「資本業務提携契約」 | **379→180; `capital_affiliate`; 現行比率未確定（最後に確認できた公表値25.0%）** | 2022年MFL公式増資資料で25.0%。農林中央金庫公式グループ会社一覧もMFLを関連会社として掲載。調査時点の比率を示す新しい公式資料は確認できないため、現行比率は確定できない。 |
| 1312 | 799 東京センチュリー株式会社 | 180→799; affiliate; ratio NULL; 「資本業務提携契約」 | **799→180; `capital_affiliate`; 25** | 東京センチュリー公式「国内関係会社」一覧（2026-04-01現在）はMFLを持分法適用関連会社、議決権比率25.0%と記載。 |

## 公式公開資料

各ページの参照日は2026-12-04。ウェブページには個別の更新日がないものがあるため、該当ページの記載内容・明示日付を locator とした。

1. [MUFG F&Lソリューションズ会社概要](https://www.fl.mufg.jp/company/group/fls/) — 「会社概要 > 株主」、沿革「2022年8月」。MFL 100%。参照日 2026-12-04。
2. [PT MUFG Finance and Leasing Indonesia 会社概要](https://www.fl.mufg.jp/company/group/indonesia.html) — 「会社概要 > 株主」、沿革「2026年2月」「2026年7月」。85% / 9.4% / 5.6%。参照日 2026-12-04。
3. [MUFG F&L (Thailand) 会社概要](https://www.fl.mufg.jp/company/group/thailand.html) — 「会社概要 > 株主」。MFL 49%、他株主の内訳。参照日 2026-12-04。
4. [MUFG Finance and Leasing Philippines 会社概要](https://www.fl.mufg.jp/company/group/philippines.html) — 「会社概要 > 株主」。MFL 60%、Holding 40%、引受優先株100%。参照日 2026-12-04。
5. [東銀融資租賃（天津）会社概要](https://www.fl.mufg.jp/company/group/tianjin.html) — 「会社概要 > 株主」「子会社」。天津のMFL 100%と上海会社が天津の子会社であること。比率は記載なし。参照日 2026-12-04。
6. [MUFG F&L Mexico 会社概要](https://www.fl.mufg.jp/company/group/mexico.html) — 「会社概要 > 株主」「子会社」。Mexico 99.9%、SOFOMの直接親はMexico会社、持分99.9%。参照日 2026-12-04。
7. [Komatsu BOTL Finance CIS 会社概要](https://www.fl.mufg.jp/company/group/russia.html) — 「Company Overview > Stockholders」。Komatsu CIS 60%、MFL 40%。参照日 2026-12-04。
8. [MFL 2022年6月23日付第三者割当増資・資本業務提携発表](https://www.fl.mufg.jp/news/pdf/202206231.pdf) — p.2「増資後の出資比率」表。MUFG連結27.7%、うち三菱UFJ銀行22.3%、農林中金25.0%、東京センチュリー25.0%。公表日 2022-06-23。
9. [MUFG 2026年定時株主総会招集通知](https://www.mufg.jp/dam/ir/stock/meeting/pdf/convocation2606_ja.pdf) — p.51（PDF表示ページでは事業報告のp.50）、MFLについてMUFGが有する子会社等議決権比率38.85%。資料は2026年6月総会、参照日 2026-12-04。グループ集計値で、直接保有比率ではない。
10. [農林中央金庫 グループ会社一覧](https://www.nochubank.or.jp/about/subsidiaries/) — 「MUFGファイナンス＆リーシング（株）」を掲載。参照日 2026-12-04。
11. [東京センチュリー 国内関係会社](https://www.tokyocentury.co.jp/jp/company/info/domestic/) — 「持分法適用関連会社」節、2026年4月1日現在。MFLの議決権比率25.0%。参照日 2026-12-04。
12. [MFL 会社概要](https://www.fl.mufg.jp/company/profile.html) — 「主な株主」。三菱UFJ銀行、農林中央金庫、東京センチュリーを株主と列挙（比率はなし）。参照日 2026-12-04。
13. [MFL グループ会社一覧](https://www.fl.mufg.jp/company/group/) — 海外子会社一覧と事業地域を照合。参照日 2026-12-04。

## 未解決・データ制約

- row 1302（上海）の直接親が天津であることは確認できたが、現在比率を示す公式資料が確認できない。提案は比率 `NULL` とし、100%を維持する場合も要追加根拠。
- row 1310（MUFG銀行）は直接出資者としての辺に直すべきだが、22.3%は2022年増資後の公表値。2026年時点の銀行単独比率は公式公開資料から確認できなかった。MUFG連結38.85%を銀行単独値に流用してはならない。
- row 1311（農林中央金庫）は直接出資者かつ関連会社の関係を確認できたが、25.0%は2022年増資後の最後に確認できた値。2026年時点の比率は公式公開資料から確認できないため現行比率未確定。
- row 1240のMUFG連結38.85%は現行のグループ議決権比率だが、直接株主を表すデータモデル上、銀行の直接出資辺との二重計上を避けるため無効化を提案。グループ支配の別概念として保持したい場合は、直接資本辺と区別できる relation model が必要。
- row 1289（フィリピン）はMFL保有の優先株100%と普通株60%が併記される。現行 `ratio` が議決権/持株のどちらを示すか、モデル定義上明確でない。ここでは直接株主情報の普通株比率60%を提案し、優先株100%を備考に残す。Holding Philippines 40%分の会社レコードはローカルDBに見当たらず、別辺追加には会社マスタ整備が必要。
- row 1271、1257、1281、1289、1297、1302、1305、1307、1309の改称は2025-10-01以降の公式社名に合わせた。変更の公式一覧: [2025年10月1日付社名変更のお知らせ](https://www.fl.mufg.jp/news/pdf/20251001.pdf) — p.2、現行名対応表。なお Indonesia は2026-07改称の別ページがより新しい。

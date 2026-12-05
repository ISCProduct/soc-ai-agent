# データリリースパッケージ

環境反映用データは、確認済みの版ごとに `automation/company_dataset/releases/<release_id>/` に置きます。
リリースIDは英数字・ドット・ハイフン・アンダースコアのみです。

各リリースディレクトリには次の2ファイルを含めます。対象がない場合もヘッダーだけのCSVを置きます。

- `companies.csv`: [取込仕様](../../../docs/requirements/company-data-import.md) の企業CSV列
- `relations.csv`: 同仕様の関係CSV列

PRで出典・対象行・件数をレビューしてから、developでdry-runし、stagingで確認後、mainからproductionへ適用します。出典のない推測データや、ローカルDBの全件ダンプをそのままリリースに含めないでください。

Actions の `Import company dataset` は既定が dry-run です。apply は既存の `staging` / `production` GitHub Environment を通し、更新前backupを同じ環境のS3バケットの `company-data-import-backups/<target>/` に保存してからDBトランザクションを開始します。rollback時は対象環境で同じworkflowの `restore` を選び、backup S3 keyを指定します。

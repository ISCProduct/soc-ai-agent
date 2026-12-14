-- 学校ごとの SAML ログインは提供しないことにしたので、設定の表を削除する（SOCAIAGENT-990）。
-- 作り直しは down で行う（データは戻らない）。
DROP TABLE IF EXISTS school_saml_configs;

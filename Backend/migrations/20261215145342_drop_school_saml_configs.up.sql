-- 学校ごとの SAML ログインは提供しないことにしたので、設定の表を削除する（SOCAIAGENT-990）。
-- 作り直しは down で行う（データは戻らない）。
-- 削除は意図したもの（SOCAIAGENT-990）。Atlas の破壊的変更の検査を、この文だけ外す。
-- atlas:nolint DS102
DROP TABLE IF EXISTS school_saml_configs;

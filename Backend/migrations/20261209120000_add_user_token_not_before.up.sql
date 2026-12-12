-- パスワード再設定後に、それ以前に発行した X-User-Token (JWT) を失効させる (#1155 の管理者トークンと同型)。
ALTER TABLE `users`
  ADD COLUMN `user_token_not_before` datetime(3) DEFAULT NULL
  AFTER `admin_token_not_before`;
package repositories

import "testing"

// 保存ロック用プールは問い合わせ用(DB_MAX_OPEN_CONNS)と別枠で RDS の接続を使うので、
// 同時保存に要る本数だけに絞る。DB_MAX_OPEN_CONNS に引きずられて増えないこと。
func TestOpenRealtimeLockDBLimitsPool(t *testing.T) {
	tests := []struct {
		name     string
		lockEnv  string
		wantOpen int
	}{
		{name: "既定は5本", lockEnv: "", wantOpen: defaultRealtimeLockMaxConns},
		{name: "環境変数で上書きできる", lockEnv: "2", wantOpen: 2},
		{name: "不正値は既定", lockEnv: "0", wantOpen: defaultRealtimeLockMaxConns},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("DB_MAX_OPEN_CONNS", "30")
			t.Setenv("DB_REALTIME_LOCK_MAX_CONNS", tt.lockEnv)
			// sql.Open は接続しないので、到達しないアドレスでよい。
			db, err := openRealtimeLockDB("u:p@tcp(127.0.0.1:1)/x")
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			if got := db.Stats().MaxOpenConnections; got != tt.wantOpen {
				t.Fatalf("MaxOpenConnections = %d, want %d", got, tt.wantOpen)
			}
		})
	}
}

package internal

import "testing"

func TestProfileConfigurationIsolation(t *testing.T) {
	t.Setenv("MYSQL_PASSWORD", "process-secret")
	t.Setenv("ALLOW_DDL", "true")
	t.Setenv("DB_USE_TLS", "true")
	env := map[string]string{"MYSQL_HOST": "host-a", "MYSQL_USER": "user-a", "MYSQL_DATABASE": "db-a", "MYSQL_PASSWORD": "secret-a", "MAX_SAFE_ROWS": "7", "SAFETY_KEY": "key-a", "ALLOWED_TABLES": "orders", "DB_TYPE": "mysql"}
	a := NewClientWithEnv(func(key string) string { return env[key] })
	b := NewClientWithEnv(func(key string) string { return "" })
	if a.config.Database != "db-a" || a.config.Password != "secret-a" || a.config.DBType != DBTypeMySQL {
		t.Fatal("profile settings not applied")
	}
	if b.config.Password != "" || !b.securityConfig.BlockDDL || b.config.UseTLS {
		t.Fatal("profile inherited process settings")
	}
	if a.securityConfig.MaxSafeRows != 7 || a.securityConfig.SafetyKey != "key-a" || len(a.securityConfig.AllowedTables) != 1 {
		t.Fatal("profile policy not applied")
	}
	if a.securityConfig == b.securityConfig || a.db != nil || b.db != nil {
		t.Fatal("profiles share state or connect eagerly")
	}
	legacy := NewClient()
	if legacy.config.Password != "process-secret" || legacy.securityConfig.BlockDDL || !legacy.config.UseTLS {
		t.Fatal("legacy environment behavior changed")
	}
}

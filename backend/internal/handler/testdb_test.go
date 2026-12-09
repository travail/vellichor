package handler

import "testing"

func TestCheckTestDatabaseURL(t *testing.T) {
	tests := []struct {
		name    string
		dsn     string
		wantErr bool
	}{
		{"test database URL", "postgres://u:p@127.0.0.1:5432/vellichor_test?sslmode=disable", false},
		{"keyword form", "host=127.0.0.1 user=u dbname=vellichor_test sslmode=disable", false},
		{"development database", "postgres://u:p@127.0.0.1:5432/vellichor_development?sslmode=disable", true},
		{"production database", "postgres://u:p@127.0.0.1:5432/vellichor_production", true},
		{"old shared database", "postgres://u:p@127.0.0.1:5432/vellichor?sslmode=disable", true},
		{"_test only in the middle", "postgres://u:p@127.0.0.1:5432/vellichor_test_old", true},
		{"unparsable", "postgres://u:p@127.0.0.1:notaport/vellichor_test", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := checkTestDatabaseURL(tt.dsn)
			if (err != nil) != tt.wantErr {
				t.Errorf("checkTestDatabaseURL(%q) error = %v, wantErr %v", tt.dsn, err, tt.wantErr)
			}
		})
	}
}

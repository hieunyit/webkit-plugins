package main

import "testing"

func TestRequireLoopbackDB(t *testing.T) {
	for dsn, allow := range map[string]bool{
		"postgres://u:p@127.0.0.1:5432/d": true, "postgres://u:p@localhost/d": true, "postgres://u:p@[::1]:5432/d": true,
		"host=/var/run/postgresql dbname=d": true, "postgres://u:p@db.example.com/d": false, "postgres://u:p@10.0.0.5/d": false,
	} {
		if err := requireLoopbackDB(dsn, false); (err == nil) != allow {
			t.Errorf("%q: err = %v, want allowed = %v", dsn, err, allow)
		}
	}
	if err := requireLoopbackDB("postgres://u:p@10.0.0.5/d", true); err != nil {
		t.Errorf("explicit flag: %v", err)
	}
}

package harness_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	model "github.com/allotroper/floqex/api/app/models/harness"
	"github.com/allotroper/floqex/api/app/services/harness"
	"github.com/allotroper/floqex/api/database/migrations"
	"github.com/allotroper/floqex/api/library/migrate"
	"github.com/allotroper/floqex/api/library/snowflake"
	"github.com/allotroper/floqex/api/tests/internal/skillstore"
	"gorm.io/driver/postgres"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

var owner = model.Scope{WorkspaceID: "10", UserID: "20", AppID: "30"}

func openDB(t *testing.T, d gorm.Dialector) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(d, &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	conn, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	conn.SetMaxOpenConns(1)
	t.Cleanup(func() { conn.Close() })
	return db
}

func seed(t *testing.T, db *gorm.DB) {
	t.Helper()
	snowflake.InitSnowflakeNode()
	migrations.Initialize()
	m := migrate.Migrator{Folder: "../../../../database/migrations", DB: db, Migrator: db.Migrator()}
	for range 2 {
		if err := m.Up(); err != nil {
			t.Fatal(err)
		}
	}
	for _, q := range []string{
		"INSERT INTO users (id,name) VALUES (20,'Alice'),(21,'Bob')",
		"INSERT INTO workspace_has_users (id,workspace_id,user_id) VALUES (1,10,20),(2,10,21)",
		"INSERT INTO core_apps (id,workspace_id,user_id,name,mode) VALUES (30,10,20,'test','harness'),(31,10,21,'second','harness')",
	} {
		if err := db.Exec(q).Error; err != nil {
			t.Fatal(err)
		}
	}
}

func database(t *testing.T) *gorm.DB {
	t.Helper()
	db := openDB(t, sqlite.Open(":memory:"))
	seed(t, db)
	return db
}

func service(t *testing.T, db *gorm.DB, tools map[string]harness.Tool) *harness.Service {
	t.Helper()
	s, err := harness.New(db, tools)
	if err != nil {
		t.Fatal(err)
	}
	return s
}
func worker(s *harness.Service, owner string) harness.Worker {
	return harness.Worker{Service: s, Owner: owner, Lease: time.Minute, Poll: time.Millisecond * 25}
}
func count(t *testing.T, db *gorm.DB, m any, want int64) {
	t.Helper()
	var n int64
	if err := db.Model(m).Count(&n).Error; err != nil || n != want {
		t.Fatalf("%T count=%d want=%d error=%v", m, n, want, err)
	}
}

func sample(ctx context.Context, c harness.Call) (json.RawMessage, error) {
	return c.Input, nil
}
func plan() []harness.Action {
	return []harness.Action{{Kind: "read", Input: json.RawMessage(`{"amount":3600}`)}}
}
func runStep(t *testing.T, w harness.Worker) {
	t.Helper()
	if ok, err := w.Once(t.Context()); !ok || err != nil {
		t.Fatalf("worker ran=%t err=%v", ok, err)
	}
}

func TestHarnessSubmission(t *testing.T) {
	db := database(t)
	s := service(t, db, map[string]harness.Tool{"read": {Effect: harness.ReadOnly, Execute: sample}})
	ctx := t.Context()
	if err := db.Exec("CREATE TRIGGER inject BEFORE INSERT ON harness_events BEGIN SELECT RAISE(ABORT, 'event failure'); END").Error; err != nil {
		t.Fatal(err)
	}
	if _, err := s.Submit(ctx, owner, "req", plan()); err == nil {
		t.Fatal("event error must abort submission")
	}
	for _, m := range []any{&model.Run{}, &model.Step{}, &model.Outbox{}} {
		count(t, db, m, 0)
	}
	if err := db.Exec("DROP TRIGGER inject").Error; err != nil {
		t.Fatal(err)
	}
	r, err := s.Submit(ctx, owner, "req", plan())
	if err != nil {
		t.Fatal(err)
	}
	dup, err := s.Submit(ctx, owner, "req", plan())
	if err != nil || r.ID != dup.ID {
		t.Fatal("duplicate submission", err)
	}
	changed := plan()
	changed[0].Input = json.RawMessage("{}")
	if _, err := s.Submit(ctx, owner, "req", changed); !errors.Is(err, harness.ErrConflict) {
		t.Fatal("reused key", err)
	}
	for _, m := range []any{&model.Run{}, &model.Step{}, &model.Event{}, &model.Outbox{}} {
		count(t, db, m, 1)
	}
	for _, scope := range []model.Scope{{WorkspaceID: "10", UserID: "21", AppID: "31"}, {WorkspaceID: "10", UserID: "21", AppID: "30"}, {WorkspaceID: "99", UserID: "20", AppID: "30"}} {
		if _, err := s.Events(ctx, scope, r.ID, 0); !errors.Is(err, harness.ErrDenied) {
			t.Fatal("event scope leak", err)
		}
		if _, err := s.Result(ctx, scope, r.ID, 0); !errors.Is(err, harness.ErrDenied) {
			t.Fatal("receipt scope leak", err)
		}
	}
	if err := db.Exec("UPDATE users SET disabled_at=CURRENT_TIMESTAMP WHERE id=20").Error; err != nil {
		t.Fatal(err)
	}
	if _, err := worker(s, "a").Once(ctx); !errors.Is(err, harness.ErrDenied) {
		t.Fatal("disabled principal", err)
	}
	count(t, db, &model.Checkpoint{}, 0)
}

func expire(t *testing.T, db *gorm.DB) {
	t.Helper()
	x := db.Model(&model.Step{}).Where("status = ?", harness.Running).Update("lease_until", 0)
	if x.Error != nil || x.RowsAffected != 1 {
		t.Fatal("could not simulate expired lease", x.Error)
	}
}
func TestHarnessCheckpointRecovery(t *testing.T) {
	for _, found := range []bool{true, false} {
		t.Run(fmt.Sprintf("receipt_%t", found), func(t *testing.T) {
			db := database(t)
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			reads, writes, lookups := 0, 0, 0
			var operation string
			tools := map[string]harness.Tool{
				"read": {Effect: harness.ReadOnly, Execute: func(ctx context.Context, c harness.Call) (json.RawMessage, error) {
					reads++
					return c.Input, nil
				}},
				"write": {Effect: harness.ExternalWrite, Execute: func(ctx context.Context, c harness.Call) (json.RawMessage, error) {
					writes++
					if string(c.Previous) != string(plan()[0].Input) {
						t.Fatal("missing checkpoint")
					}
					operation = c.OperationID
					cancel() // external effect committed, worker stopped before persisting receipt
					return json.RawMessage("42"), nil
				}, Lookup: func(ctx context.Context, c harness.Call) (json.RawMessage, bool, error) {
					lookups++
					if c.OperationID != operation || operation == "" {
						t.Fatal("new logical operation on recovery")
					}
					return json.RawMessage("42"), found, nil
				}},
			}
			s := service(t, db, tools)
			r, err := s.Submit(ctx, owner, "req", append(plan(), harness.Action{Kind: "write", Input: json.RawMessage("{}")}))
			if err != nil {
				t.Fatal(err)
			}
			w := worker(s, "worker-1")
			runStep(t, w)
			if _, err := w.Once(ctx); !errors.Is(err, context.Canceled) {
				t.Fatal(err)
			}
			expire(t, db)
			w = worker(service(t, db, tools), "worker-2")
			runStep(t, w)
			if ok, err := w.Once(t.Context()); ok || err != nil {
				t.Fatal("redelivery found work", err)
			}
			if reads != 1 || writes != 1 || lookups != 1 {
				t.Fatalf("reads=%d writes=%d lookups=%d", reads, writes, lookups)
			}
			final, err := s.Run(t.Context(), owner, r.ID)
			if err != nil {
				t.Fatal(err)
			}
			want := harness.NeedsReconciliation
			if found {
				want = harness.Succeeded
				if res, err := s.Result(t.Context(), owner, r.ID, 1); err != nil || string(res) != "42" {
					t.Fatal("receipt missing", err)
				}
				count(t, db, &model.Checkpoint{}, 2)
			} else {
				count(t, db, &model.Checkpoint{}, 1)
			}
			if final.Status != want {
				t.Fatalf("got %s want %s", final.Status, want)
			}
			events, err := s.Events(t.Context(), owner, r.ID, 1)
			if err != nil || len(events) != 5 || events[4].Status != want {
				t.Fatalf("unexpected events %v %v", events, err)
			}
			for i, e := range events {
				if e.Seq != int64(i+2) {
					t.Fatal("event gap")
				}
			}
			count(t, db, &model.Attempt{}, 3)
			count(t, db, &model.Operation{}, 2)
		})
	}
}

func TestHarnessLostAcknowledgement(t *testing.T) {
	for _, found := range []bool{true, false} {
		t.Run(fmt.Sprintf("confirmed_%t", found), func(t *testing.T) {
			db := database(t)
			lost := errors.New("response lost")
			var operation string
			writes, lookups := 0, 0
			s := service(t, db, map[string]harness.Tool{
				"write": {Effect: harness.ExternalWrite, Execute: func(ctx context.Context, c harness.Call) (json.RawMessage, error) {
					writes++
					operation = c.OperationID
					return nil, lost
				}, Lookup: func(ctx context.Context, c harness.Call) (json.RawMessage, bool, error) {
					lookups++
					if operation == "" || c.OperationID != operation || c.Scope != owner {
						t.Fatal("lookup outside original operation")
					}
					return json.RawMessage("42"), found, nil
				}},
			})
			r, err := s.Submit(t.Context(), owner, "req", []harness.Action{{Kind: "write", Input: json.RawMessage("{}")}})
			if err != nil {
				t.Fatal(err)
			}
			w := worker(s, "writer")
			worked, err := w.Once(t.Context())
			if !worked || writes != 1 || lookups != 1 || (found && err != nil) || (!found && !errors.Is(err, lost)) {
				t.Fatalf("worked=%t writes=%d lookups=%d err=%v", worked, writes, lookups, err)
			}
			if ok, err := w.Once(t.Context()); ok || err != nil {
				t.Fatal("ambiguous write was rescheduled", err)
			}
			final, err := s.Run(t.Context(), owner, r.ID)
			if err != nil {
				t.Fatal(err)
			}
			if found {
				if res, err := s.Result(t.Context(), owner, r.ID, 0); err != nil || string(res) != "42" || final.Status != harness.Succeeded || final.ErrorCode != "" {
					t.Fatal("confirmed write not recovered", final.Status, err)
				}
			} else {
				if final.Status != harness.NeedsReconciliation || final.ErrorCode != "write_unconfirmed" {
					t.Fatal("unconfirmed write incorrectly resolved", final.Status)
				}
				count(t, db, &model.Checkpoint{}, 0)
			}
		})
	}
}

func testLeaseRace(t *testing.T, db, other *gorm.DB) {
	started, release := make(chan struct{}), make(chan struct{})
	defer func() {
		select {
		case <-release:
		default:
			close(release)
		}
	}()
	var calls atomic.Int32
	tools := map[string]harness.Tool{"read": {Effect: harness.ReadOnly, Execute: func(ctx context.Context, c harness.Call) (json.RawMessage, error) {
		if calls.Add(1) == 1 {
			close(started)
			<-release
			return json.RawMessage("1"), nil
		}
		return json.RawMessage("2"), nil
	}}}
	first, second := service(t, db, tools), service(t, other, tools)
	ctx := t.Context()
	var wg sync.WaitGroup
	var rs [2]model.Run
	var es [2]error
	for i, s := range []*harness.Service{first, second} {
		wg.Go(func() { rs[i], es[i] = s.Submit(ctx, owner, "parallel", plan()) })
	}
	wg.Wait()
	if es[0] != nil || es[1] != nil || rs[0].ID != rs[1].ID {
		t.Fatalf("parallel submit: %v", es)
	}
	done := make(chan error, 1)
	go func() { _, err := worker(first, "a").Once(ctx); done <- err }()
	select {
	case <-started:
	case err := <-done:
		t.Fatal("worker did not run", err)
	case <-time.After(5 * time.Second):
		t.Fatal("claim timeout")
	}
	w := worker(second, "b")
	if ok, err := w.Once(ctx); ok || err != nil {
		t.Fatal("stole active lease", err)
	}
	expire(t, other)
	runStep(t, w)
	close(release)
	if err := <-done; !errors.Is(err, harness.ErrLeaseLost) {
		t.Fatal("late commit", err)
	}
	if result, err := first.Result(ctx, owner, rs[0].ID, 0); string(result) != "2" || err != nil {
		t.Fatalf("wrong winner: %s %v", result, err)
	}
	count(t, db, &model.Checkpoint{}, 1)
	count(t, db, &model.Attempt{}, 2)
}

func TestHarnessLeaseFencing(t *testing.T) {
	db := database(t)
	testLeaseRace(t, db, db)
}

func postgresPair(t *testing.T) (*gorm.DB, *gorm.DB) {
	t.Helper()
	port := os.Getenv("FLOQEX_TEST_HARNESS_PG_PORT")
	if port == "" {
		t.Skip("set FLOQEX_TEST_HARNESS_PG_PORT to an isolated local harness_test container")
	}
	if n, err := strconv.Atoi(port); err != nil || n <= 0 || n > 65535 {
		t.Fatal("invalid local port")
	}
	dsn := "host=127.0.0.1 user=postgres sslmode=disable dbname=harness_test port=" + port
	admin := openDB(t, postgres.Open(dsn))
	schema := fmt.Sprintf("harness_test_%d", time.Now().UnixNano())
	if err := admin.Exec("CREATE SCHEMA " + schema).Error; err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := admin.Exec("DROP SCHEMA " + schema + " CASCADE").Error; err != nil {
			t.Error(err)
		}
	})
	dsn += " search_path=" + schema
	db := openDB(t, postgres.Open(dsn))
	seed(t, db)
	other := openDB(t, postgres.Open(dsn))
	return db, other
}

func TestHarnessPostgres(t *testing.T) {
	db, other := postgresPair(t)
	testLeaseRace(t, db, other)
	testAgentParallelJoin(t, db, other)
	testAgentPostgresSubmission(t, db, other)
	t.Run("ImageHistory", func(t *testing.T) { db, _ := postgresPair(t); testAgentImageHistory(t, db) })
	t.Run("FileHistory", func(t *testing.T) { db, _ := postgresPair(t); testAgentFileHistory(t, db) })
	t.Run("FileApprovalRecovery", func(t *testing.T) { db, _ := postgresPair(t); testAgentFileApprovalRecovery(t, db) })
	t.Run("PlazaDocuments", func(t *testing.T) { db, _ := postgresPair(t); testAgentPlazaDocuments(t, db) })
	t.Run("WorkflowJoin", func(t *testing.T) { left, right := postgresPair(t); testWorkflowRoles(t, left, right) })
	t.Run("APIApproval", func(t *testing.T) {
		left, right := postgresPair(t)
		testAPIApprovalHTTP(t, left, right, "stream")
	})
	t.Run("ResponsePolicy", func(t *testing.T) {
		for _, details := range []bool{true, false} {
			left, _ := postgresPair(t)
			testPlazaStream(t, left, details)
		}
		left, _ := postgresPair(t)
		f := newTools(t, left)
		f.config.IncludeSteps = new(true)
		f.config.Stream = false
		f.config = save(t, left, owner, f.config)
		publish(t, left, owner, f.config)
		testStepsJSON(t, f, newStepsClient(t, left, true))
	})
	t.Run("APIKeyApproval", func(t *testing.T) {
		left, _ := postgresPair(t)
		testAPIKeyApproval(t, left, "approve")
	})
	t.Run("APIMCPError", func(t *testing.T) {
		left, _ := postgresPair(t)
		testAPIMCPError(t, left, "sync")
	})
	t.Run("API", func(t *testing.T) {
		left, right := postgresPair(t)
		testHarnessAPIIsolation(t, left, right)
		left, right = postgresPair(t)
		testHarnessAPIPermissions(t, left, right)
		left, right = postgresPair(t)
		testHarnessAPIRun(t, left, right)
	})
	t.Run("Skills", func(t *testing.T) {
		db, _ := postgresPair(t)
		ctx := skillstore.NewContext(t.Context())
		db = db.WithContext(ctx)
		if err := db.Exec("UPDATE workspace_has_users SET role=CASE WHEN user_id=20 THEN 'owner' ELSE 'member' END").Error; err != nil {
			t.Fatal(err)
		}
		exerciseScripts(t, ctx, db, setupTeam(t, db))
	})
	t.Run("MCP", func(t *testing.T) {
		left, right := postgresPair(t)
		f := newTools(t, left)
		s, v := f.start(t, "set_price")
		second, err := harness.NewAgentService(right, nil)
		if err != nil {
			t.Fatal(err)
		}
		checkApproval(t, f, s, second, v, "set_price")
	})
}

func TestHarnessRecoveryPriority(t *testing.T) {
	db := database(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	tools := map[string]harness.Tool{"read": {Effect: harness.ReadOnly, Execute: func(ctx context.Context, c harness.Call) (json.RawMessage, error) { cancel(); return c.Input, nil }}}
	s := service(t, db, tools)
	r, err := s.Submit(ctx, owner, "old", append(plan(), plan()...))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := worker(s, "first").Once(ctx); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	expire(t, db)
	runStepAfterRestart := worker(s, "replacement")
	if _, err = s.Submit(t.Context(), owner, "new", plan()); err != nil {
		t.Fatal(err)
	}
	runStep(t, runStepAfterRestart)
	if _, err = s.Result(t.Context(), owner, r.ID, 0); err != nil {
		t.Fatal("expired lease starved", err)
	}
	if err := db.Model(&model.Checkpoint{}).Where("run_id = ?", r.ID).Update("schema_version", 999).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := runStepAfterRestart.Once(t.Context()); !errors.Is(err, harness.ErrCheckpoint) {
		t.Fatal(err)
	}
	final, err := s.Run(t.Context(), owner, r.ID)
	if err != nil || final.Status != harness.Failed || final.ErrorCode != "invalid_checkpoint" {
		t.Fatalf("invalid checkpoint not quarantined: %v %v", final, err)
	}
	runStep(t, runStepAfterRestart)
	if ok, err := runStepAfterRestart.Once(t.Context()); err != nil || ok {
		t.Fatal("unbounded retries", err)
	}
}

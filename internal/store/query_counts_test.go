package store

import (
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Dvorinka/crowsnest/internal/testdb"
)

func tracedStore(t *testing.T) (*Store, *countingQueryTracer) {
	t.Helper()
	pool := testdb.New(t)
	tracer := &countingQueryTracer{}
	cfg := pool.Config()
	cfg.ConnConfig = cfg.ConnConfig.Copy()
	cfg.ConnConfig.Tracer = tracer
	tracedPool, err := pgxpool.NewWithConfig(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(tracedPool.Close)
	return New(tracedPool), tracer
}

func TestListConversationsCustomerLoadIsConstant(t *testing.T) {
	ctx := t.Context()
	st, tracer := tracedStore(t)
	if _, err := st.DB().Exec(ctx, `
		INSERT INTO customers (id, workspace_id, email, name) VALUES
			('cus_q1', 'ws_default', 'q1@example.test', 'Q1'),
			('cus_q2', 'ws_default', 'q2@example.test', 'Q2'),
			('cus_q3', 'ws_default', 'q3@example.test', 'Q3');
		INSERT INTO conversations (id, project_id, customer_id, subject) VALUES
			('conv_q1', 'proj_default', 'cus_q1', 'One'),
			('conv_q2', 'proj_default', 'cus_q2', 'Two'),
			('conv_q3', 'proj_default', 'cus_q3', 'Three')`); err != nil {
		t.Fatal(err)
	}
	tracer.queries.Store(0)
	convs, err := st.ListConversations(ctx, "", "", "", "", 100)
	if err != nil {
		t.Fatal(err)
	}
	if n := tracer.queries.Load(); n != 2 {
		t.Errorf("ListConversations with 3 conversations issued %d queries, want 2 (list + one customer batch)", n)
	}
	if len(convs) != 3 {
		t.Fatalf("conversations = %d, want 3", len(convs))
	}
	for _, conv := range convs {
		if conv.Customer == nil || conv.Customer.ID != conv.CustomerID {
			t.Errorf("conversation %s customer = %+v, want %s", conv.ID, conv.Customer, conv.CustomerID)
		}
	}
}

func TestHostAndContainerListsAreConstant(t *testing.T) {
	ctx := t.Context()
	st, tracer := tracedStore(t)
	if _, err := st.DB().Exec(ctx, `
		INSERT INTO hosts (id, project_id, entity_id, name, token_hash, token_prefix, status, last_seen_at) VALUES
			('host_q1', 'proj_default', 'ent_q1', 'node-q1', decode('aa', 'hex'), 'cht_aaaaaaaa', 'up', now()),
			('host_q2', 'proj_default', 'ent_q2', 'node-q2', decode('bb', 'hex'), 'cht_bbbbbbbb', 'up', now());
		INSERT INTO host_containers (id, project_id, host_id, container_id, name) VALUES
			('ctr_q1', 'proj_default', 'host_q1', 'web', 'web'),
			('ctr_q2', 'proj_default', 'host_q1', 'db', 'db'),
			('ctr_q3', 'proj_default', 'host_q2', 'api', 'api')`); err != nil {
		t.Fatal(err)
	}

	tracer.queries.Store(0)
	hosts, err := st.ListHosts(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	counts, err := st.HostContainerCounts(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if n := tracer.queries.Load(); n != 2 {
		t.Errorf("host list + container counts issued %d queries, want 2", n)
	}
	if len(hosts) != 2 || counts["host_q1"] != 2 || counts["host_q2"] != 1 {
		t.Errorf("hosts=%d counts=%v", len(hosts), counts)
	}

	tracer.queries.Store(0)
	containers, err := st.ListProjectContainers(ctx, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if n := tracer.queries.Load(); n != 1 {
		t.Errorf("ListProjectContainers for 2 hosts issued %d queries, want 1", n)
	}
	if len(containers) != 3 {
		t.Errorf("containers = %d, want 3", len(containers))
	}

	tracer.queries.Store(0)
	if _, err := st.GetHost(ctx, "host_q1"); err != nil {
		t.Fatal(err)
	}
	hostContainers, err := st.ListHostContainers(ctx, "host_q1")
	if err != nil {
		t.Fatal(err)
	}
	if n := tracer.queries.Load(); n != 2 {
		t.Errorf("host detail DB queries = %d, want 2 (host + containers)", n)
	}
	if len(hostContainers) != 2 {
		t.Errorf("host detail containers = %d, want 2", len(hostContainers))
	}
}

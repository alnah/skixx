package browser

import "testing"

func TestWithRequestPolicyPropagatesToPoolAndWorkerOptions(t *testing.T) {
	policy := ReadOnlyRequestPolicy()
	pool := NewPool(1, WithRequestPolicy(policy))
	if pool.config.requestPolicy.Mode != policy.Mode {
		t.Fatalf("pool request policy = %#v", pool.config.requestPolicy)
	}
	if options := pool.config.workerOptions(); options.RequestPolicy.Mode != policy.Mode {
		t.Fatalf("worker options request policy = %#v", options.RequestPolicy)
	}
}

func TestPersistentServiceDefaultConnectorCarriesPolicy(t *testing.T) {
	policy := InteractiveRequestPolicy()
	service := NewPersistentService(PersistentServiceOptions{Policy: policy})
	connector, ok := service.connector.(moliPersistentConnector)
	if !ok {
		t.Fatalf("default connector type = %T, want moliPersistentConnector", service.connector)
	}
	if connector.RequestPolicy.Mode != policy.Mode {
		t.Fatalf("connector policy = %#v", connector.RequestPolicy)
	}
}

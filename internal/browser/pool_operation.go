package browser

import "context"

// withDomainWorker validates rawURL, serializes work by registrable domain, and
// runs use on one acquired worker.
func (pool *Pool) withDomainWorker(ctx context.Context, rawURL string, use func(Worker) error) error {
	releaseDomain, err := pool.acquireNavigationDomain(ctx, rawURL)
	if err != nil {
		return err
	}
	defer releaseDomain()

	worker, err := pool.Acquire(ctx)
	if err != nil {
		return err
	}
	operationErr := use(worker)
	if isFatalWorkerError(operationErr) {
		pool.Discard(worker)
		return operationErr
	}
	pool.Release(worker)
	return operationErr
}

// acquireNavigationDomain validates a navigation target and reserves its domain
// slot for the duration of one navigation-scoped operation.
func (pool *Pool) acquireNavigationDomain(ctx context.Context, rawURL string) (func(), error) {
	if pool.config.engine == EngineObscura {
		if err := validateObscuraNavigation(ctx, rawURL, pool.config.egressPolicy); err != nil {
			return nil, err
		}
	} else if err := ValidateNavigationURL(rawURL); err != nil {
		return nil, err
	}
	return pool.domains.acquire(ctx, rawURL)
}

func (pool *Pool) withPersistentSessionWorker(
	ctx context.Context,
	request SessionRequest,
	create bool,
	use func(persistentPageWorker) error,
) error {
	return pool.withSessionWorker(ctx, request, create, func(worker Worker) error {
		persistentWorker, err := requirePersistentPageWorker(worker, pool.config.engine)
		if err != nil {
			return err
		}
		return use(persistentWorker)
	})
}

func (pool *Pool) withInteractiveSessionWorker(
	ctx context.Context,
	request SessionRequest,
	use func(interactiveWorker) error,
) error {
	return pool.withSessionWorker(ctx, request, false, func(worker Worker) error {
		interactive, err := requireInteractiveWorker(worker, pool.config.engine)
		if err != nil {
			return err
		}
		return use(interactive)
	})
}

func (pool *Pool) withAccessibleSessionWorker(
	ctx context.Context,
	request SessionRequest,
	use func(accessibleWorker) error,
) error {
	return pool.withSessionWorker(ctx, request, false, func(worker Worker) error {
		accessible, err := requireAccessibleWorker(worker, pool.config.engine)
		if err != nil {
			return err
		}
		return use(accessible)
	})
}

func (pool *Pool) withDownloadSessionWorker(
	ctx context.Context,
	request SessionRequest,
	use func(downloadWorker) error,
) error {
	return pool.withSessionWorker(ctx, request, false, func(worker Worker) error {
		downloads, err := requireDownloadWorker(worker, pool.config.engine)
		if err != nil {
			return err
		}
		return use(downloads)
	})
}

func (pool *Pool) withManualChallengeSessionWorker(
	ctx context.Context,
	request SessionRequest,
	use func(manualChallengeWorker) error,
) error {
	return pool.withSessionWorker(ctx, request, false, func(worker Worker) error {
		challenge, err := requireManualChallengeWorker(worker, pool.config.engine)
		if err != nil {
			return err
		}
		return use(challenge)
	})
}

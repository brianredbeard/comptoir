package aigateway

import (
	"context"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/redhat/chatplatform/internal/usage"
	"github.com/redhat/chatplatform/pkg/aigateway/router"
)

// BudgetLookupAdapter implements router.BudgetLookup using usage.Store.
// Caches both budget config AND spend with 30s TTL per plan's performance contract.
// Task 22: Reverted to caching full state (config + spend) to match plan requirement.
type BudgetLookupAdapter struct {
	store       *usage.Store
	cacheTTL    time.Duration
	mu          sync.RWMutex
	stateCache  map[string]*cachedBudgetState
	lastPurge   time.Time
}

type cachedBudgetState struct {
	state     *router.BudgetState // Full state: config + spend
	expiresAt time.Time
}

// NewBudgetLookupAdapter creates a budget lookup adapter with default 30s TTL.
func NewBudgetLookupAdapter(store *usage.Store) *BudgetLookupAdapter {
	return &BudgetLookupAdapter{
		store:      store,
		cacheTTL:   30 * time.Second,
		stateCache: make(map[string]*cachedBudgetState),
		lastPurge:  time.Now(),
	}
}

// GetDeploymentBudget looks up budget by deployment UUID (caches full state with 30s TTL).
func (a *BudgetLookupAdapter) GetDeploymentBudget(ctx context.Context, deploymentID uuid.UUID) (*router.BudgetState, error) {
	key := "deployment:" + deploymentID.String()
	return a.getCachedState(ctx, key, "deployment", deploymentID)
}

// GetProviderBudgetByID looks up budget by provider UUID (caches full state with 30s TTL).
func (a *BudgetLookupAdapter) GetProviderBudgetByID(ctx context.Context, providerID uuid.UUID) (*router.BudgetState, error) {
	key := "provider:" + providerID.String()
	return a.getCachedState(ctx, key, "provider", providerID)
}

// getCachedState retrieves full budget state (config + spend) from cache or DB.
// Task 22: Caches both config and spend with 30s TTL per plan's performance contract.
// Up to 30s staleness is acceptable for advisory budget enforcement.
func (a *BudgetLookupAdapter) getCachedState(ctx context.Context, cacheKey, scopeType string, scopeID uuid.UUID) (*router.BudgetState, error) {
	// Check cache (read lock)
	a.mu.RLock()
	if cached, ok := a.stateCache[cacheKey]; ok {
		if time.Now().Before(cached.expiresAt) {
			defer a.mu.RUnlock()
			return cached.state, nil
		}
	}
	a.mu.RUnlock()

	// Cache miss or expired — query DB for config
	budget, err := a.store.GetBudget(ctx, scopeType, scopeID)
	if err != nil {
		return nil, err
	}

	if budget == nil {
		// No budget configured for this scope
		return nil, nil
	}

	// Query current spend
	periodStart, _ := usage.CalculateBudgetPeriodTyped(time.Now(), budget.PeriodType, budget.ResetDay)
	spend, err := a.store.GetScopeSpend(ctx, scopeType, scopeID, periodStart)
	if err != nil {
		return nil, err
	}

	state := &router.BudgetState{
		LimitUSD:           budget.LimitUSD,
		CurrentSpend:       spend,
		Exceeded:           spend >= budget.LimitUSD,
		OverBudgetBehavior: budget.OverBudgetBehavior,
	}

	// Cache full state (write lock)
	a.mu.Lock()
	defer a.mu.Unlock()

	a.stateCache[cacheKey] = &cachedBudgetState{
		state:     state,
		expiresAt: time.Now().Add(a.cacheTTL),
	}

	// Purge expired entries every minute
	if time.Since(a.lastPurge) > time.Minute {
		now := time.Now()
		for k, v := range a.stateCache {
			if now.After(v.expiresAt) {
				delete(a.stateCache, k)
			}
		}
		a.lastPurge = now
	}

	return state, nil
}

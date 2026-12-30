//go:build integration

package postgres_test

import (
	"encoding/json"
	"errors"
	"reflect"
	"sync"
	"testing"
	"time"
	"uuid"

	"fido2-playground/backend/auth-server/internal/domain"
	"fido2-playground/backend/auth-server/internal/infrastructure/postgres"
)

func assertJSONEqual(t *testing.T, want, got []byte) {
	t.Helper()
	var wantVal, gotVal any
	if err := json.Unmarshal(want, &wantVal); err != nil {
		t.Fatalf("unmarshal want json failed: %v", err)
	}
	if err := json.Unmarshal(got, &gotVal); err != nil {
		t.Fatalf("unmarshal got json failed: %v", err)
	}
	if !reflect.DeepEqual(wantVal, gotVal) {
		t.Fatalf("json mismatch: want %s, got %s", want, got)
	}
}

func TestUserRepository_Integration(t *testing.T) {
	pool, ctx := setupIntegrationDB(t)
	repo := postgres.NewUserRepository(pool)
	baseTime := time.Date(2026, 12, 30, 8, 0, 0, 0, time.UTC)

	t.Run("ListAll returns empty non-nil slice when empty", func(t *testing.T) {
		users, err := repo.ListAll(ctx)
		if err != nil {
			t.Fatalf("expected nil error, got %v", err)
		}
		if users == nil || len(users) != 0 {
			t.Fatalf("expected empty non-nil slice, got %#v", users)
		}
	})

	u1 := domain.User{
		ID:          uuid.MustParse("10000000-0000-4000-8000-000000000001"),
		UserHandle:  []byte("[TEST]-handle-1"),
		Username:    "[TEST]-user-1",
		DisplayName: "[TEST] User 1",
		Role:        domain.RoleUser,
		CreatedAt:   baseTime,
	}
	u2 := domain.User{
		ID:          uuid.MustParse("10000000-0000-4000-8000-000000000002"),
		UserHandle:  []byte("[TEST]-handle-2"),
		Username:    "[TEST]-user-2",
		DisplayName: "[TEST] User 2",
		Role:        domain.RoleAdmin,
		CreatedAt:   baseTime.Add(1 * time.Second),
	}

	if err := repo.Create(ctx, &u2); err != nil {
		t.Fatalf("create u2 failed: %v", err)
	}
	if err := repo.Create(ctx, &u1); err != nil {
		t.Fatalf("create u1 failed: %v", err)
	}

	t.Run("FindByID, FindByUsername, FindByUserHandle match created user", func(t *testing.T) {
		byID, err := repo.FindByID(ctx, u1.ID)
		if err != nil {
			t.Fatalf("FindByID failed: %v", err)
		}
		byID.CreatedAt = byID.CreatedAt.UTC()
		if !reflect.DeepEqual(*byID, u1) {
			t.Fatalf("FindByID mismatch: expected %+v, got %+v", u1, *byID)
		}

		byName, err := repo.FindByUsername(ctx, u1.Username)
		if err != nil {
			t.Fatalf("FindByUsername failed: %v", err)
		}
		byName.CreatedAt = byName.CreatedAt.UTC()
		if !reflect.DeepEqual(*byName, u1) {
			t.Fatalf("FindByUsername mismatch: expected %+v, got %+v", u1, *byName)
		}

		byHandle, err := repo.FindByUserHandle(ctx, u1.UserHandle)
		if err != nil {
			t.Fatalf("FindByUserHandle failed: %v", err)
		}
		byHandle.CreatedAt = byHandle.CreatedAt.UTC()
		if !reflect.DeepEqual(*byHandle, u1) {
			t.Fatalf("FindByUserHandle mismatch: expected %+v, got %+v", u1, *byHandle)
		}
	})

	t.Run("Create duplicate username or user_handle returns ErrAlreadyExists", func(t *testing.T) {
		dupName := domain.User{
			ID:          uuid.MustParse("10000000-0000-4000-8000-000000000098"),
			UserHandle:  []byte("[TEST]-handle-unique"),
			Username:    u1.Username,
			DisplayName: "[TEST] Dup Name",
			Role:        domain.RoleUser,
			CreatedAt:   baseTime,
		}
		if err := repo.Create(ctx, &dupName); !errors.Is(err, domain.ErrAlreadyExists) {
			t.Fatalf("expected ErrAlreadyExists for duplicate username, got %v", err)
		}

		dupHandle := domain.User{
			ID:          uuid.MustParse("10000000-0000-4000-8000-000000000099"),
			UserHandle:  u1.UserHandle,
			Username:    "[TEST]-user-unique",
			DisplayName: "[TEST] Dup Handle",
			Role:        domain.RoleUser,
			CreatedAt:   baseTime,
		}
		if err := repo.Create(ctx, &dupHandle); !errors.Is(err, domain.ErrAlreadyExists) {
			t.Fatalf("expected ErrAlreadyExists for duplicate user_handle, got %v", err)
		}
	})

	t.Run("Find not found returns ErrNotFound", func(t *testing.T) {
		if _, err := repo.FindByID(ctx, uuid.MustParse("99999999-9999-4999-8999-999999999999")); !errors.Is(err, domain.ErrNotFound) {
			t.Fatalf("expected ErrNotFound for FindByID, got %v", err)
		}
		if _, err := repo.FindByUsername(ctx, "[TEST]-missing"); !errors.Is(err, domain.ErrNotFound) {
			t.Fatalf("expected ErrNotFound for FindByUsername, got %v", err)
		}
		if _, err := repo.FindByUserHandle(ctx, []byte("[TEST]-missing-handle")); !errors.Is(err, domain.ErrNotFound) {
			t.Fatalf("expected ErrNotFound for FindByUserHandle, got %v", err)
		}
	})

	t.Run("ListAll returns users ordered by created_at ASC, id ASC", func(t *testing.T) {
		users, err := repo.ListAll(ctx)
		if err != nil {
			t.Fatalf("ListAll failed: %v", err)
		}
		if len(users) != 2 {
			t.Fatalf("expected 2 users, got %d", len(users))
		}
		if users[0].ID != u1.ID || users[1].ID != u2.ID {
			t.Fatalf("unexpected order: %+v", users)
		}
	})
}

func TestCredentialRepository_Integration(t *testing.T) {
	pool, ctx := setupIntegrationDB(t)
	userRepo := postgres.NewUserRepository(pool)
	credRepo := postgres.NewCredentialRepository(pool)
	baseTime := time.Date(2026, 12, 30, 8, 0, 0, 0, time.UTC)

	userA := domain.User{
		ID:          uuid.MustParse("20000000-0000-4000-8000-000000000001"),
		UserHandle:  []byte("[TEST]-cred-user-a"),
		Username:    "[TEST]-cred-user-a",
		DisplayName: "[TEST] Cred User A",
		Role:        domain.RoleUser,
		CreatedAt:   baseTime,
	}
	userB := domain.User{
		ID:          uuid.MustParse("20000000-0000-4000-8000-000000000002"),
		UserHandle:  []byte("[TEST]-cred-user-b"),
		Username:    "[TEST]-cred-user-b",
		DisplayName: "[TEST] Cred User B",
		Role:        domain.RoleUser,
		CreatedAt:   baseTime.Add(time.Second),
	}
	if err := userRepo.Create(ctx, &userA); err != nil {
		t.Fatalf("create userA failed: %v", err)
	}
	if err := userRepo.Create(ctx, &userB); err != nil {
		t.Fatalf("create userB failed: %v", err)
	}

	t.Run("ListByUserID and ListAll return empty non-nil slices when empty", func(t *testing.T) {
		byUser, err := credRepo.ListByUserID(ctx, userA.ID)
		if err != nil {
			t.Fatalf("ListByUserID failed: %v", err)
		}
		if byUser == nil || len(byUser) != 0 {
			t.Fatalf("expected empty non-nil slice, got %#v", byUser)
		}

		all, err := credRepo.ListAll(ctx)
		if err != nil {
			t.Fatalf("ListAll failed: %v", err)
		}
		if all == nil || len(all) != 0 {
			t.Fatalf("expected empty non-nil slice, got %#v", all)
		}
	})

	lastUsed := baseTime.Add(10 * time.Minute)
	c1 := domain.Credential{
		ID:              uuid.MustParse("21000000-0000-4000-8000-000000000001"),
		UserID:          userA.ID,
		CredentialID:    []byte("[TEST]-cred-1"),
		PublicKey:       []byte("[TEST]-pubkey-1"),
		AttestationType: "packed",
		AAGUID:          uuid.MustParse("22000000-0000-4000-8000-000000000001"),
		SignCount:       42,
		CloneWarning:    false,
		Transports:      []string{"usb", "nfc"},
		BackupEligible:  true,
		BackupState:     false,
		IsDiscoverable:  true,
		Nickname:        "[TEST] Key 1",
		CreatedAt:       baseTime,
		LastUsedAt:      &lastUsed,
	}
	c2 := domain.Credential{
		ID:              uuid.MustParse("21000000-0000-4000-8000-000000000002"),
		UserID:          userB.ID,
		CredentialID:    []byte("[TEST]-cred-2"),
		PublicKey:       []byte("[TEST]-pubkey-2"),
		AttestationType: "none",
		AAGUID:          uuid.MustParse("22000000-0000-4000-8000-000000000002"),
		SignCount:       0,
		CloneWarning:    false,
		Transports:      []string{"internal"},
		BackupEligible:  false,
		BackupState:     false,
		IsDiscoverable:  false,
		Nickname:        "[TEST] Key 2",
		CreatedAt:       baseTime.Add(time.Second),
		LastUsedAt:      nil,
	}

	if err := credRepo.Create(ctx, &c2); err != nil {
		t.Fatalf("create c2 failed: %v", err)
	}
	if err := credRepo.Create(ctx, &c1); err != nil {
		t.Fatalf("create c1 failed: %v", err)
	}

	t.Run("FindByCredentialID returns exact credential", func(t *testing.T) {
		got, err := credRepo.FindByCredentialID(ctx, c1.CredentialID)
		if err != nil {
			t.Fatalf("FindByCredentialID failed: %v", err)
		}
		got.CreatedAt = got.CreatedAt.UTC()
		if got.LastUsedAt != nil {
			u := got.LastUsedAt.UTC()
			got.LastUsedAt = &u
		}
		if !reflect.DeepEqual(*got, c1) {
			t.Fatalf("expected %+v, got %+v", c1, *got)
		}
	})

	t.Run("Create duplicate credential_id returns ErrAlreadyExists", func(t *testing.T) {
		dup := c1
		dup.ID = uuid.MustParse("21000000-0000-4000-8000-000000000099")
		if err := credRepo.Create(ctx, &dup); !errors.Is(err, domain.ErrAlreadyExists) {
			t.Fatalf("expected ErrAlreadyExists, got %v", err)
		}
	})

	t.Run("FindByCredentialID missing returns ErrNotFound", func(t *testing.T) {
		if _, err := credRepo.FindByCredentialID(ctx, []byte("[TEST]-missing-cred")); !errors.Is(err, domain.ErrNotFound) {
			t.Fatalf("expected ErrNotFound, got %v", err)
		}
	})

	t.Run("ListByUserID and ListAll filter and order deterministically", func(t *testing.T) {
		byA, err := credRepo.ListByUserID(ctx, userA.ID)
		if err != nil {
			t.Fatalf("ListByUserID failed: %v", err)
		}
		if len(byA) != 1 || byA[0].ID != c1.ID {
			t.Fatalf("expected only c1 for userA, got %+v", byA)
		}

		all, err := credRepo.ListAll(ctx)
		if err != nil {
			t.Fatalf("ListAll failed: %v", err)
		}
		if len(all) != 2 || all[0].ID != c1.ID || all[1].ID != c2.ID {
			t.Fatalf("expected [c1, c2], got %+v", all)
		}
	})

	t.Run("UpdateUsage updates existing and returns ErrNotFound when missing", func(t *testing.T) {
		usedAt := baseTime.Add(30 * time.Minute)
		if err := credRepo.UpdateUsage(ctx, c1.CredentialID, 100, true, true, usedAt); err != nil {
			t.Fatalf("UpdateUsage failed: %v", err)
		}
		updated, err := credRepo.FindByCredentialID(ctx, c1.CredentialID)
		if err != nil {
			t.Fatalf("FindByCredentialID failed: %v", err)
		}
		if updated.SignCount != 100 || !updated.CloneWarning || !updated.BackupState || updated.LastUsedAt == nil || !updated.LastUsedAt.UTC().Equal(usedAt) {
			t.Fatalf("unexpected updated credential: %+v", *updated)
		}

		if err := credRepo.UpdateUsage(ctx, []byte("[TEST]-missing-cred"), 1, false, false, usedAt); !errors.Is(err, domain.ErrNotFound) {
			t.Fatalf("expected ErrNotFound for missing credential, got %v", err)
		}
	})

	t.Run("UpdateNickname updates existing and returns ErrNotFound when missing", func(t *testing.T) {
		if err := credRepo.UpdateNickname(ctx, c1.ID, "[TEST] Renamed Key"); err != nil {
			t.Fatalf("UpdateNickname failed: %v", err)
		}
		updated, err := credRepo.FindByCredentialID(ctx, c1.CredentialID)
		if err != nil {
			t.Fatalf("FindByCredentialID failed: %v", err)
		}
		if updated.Nickname != "[TEST] Renamed Key" {
			t.Fatalf("expected updated nickname, got %q", updated.Nickname)
		}

		if err := credRepo.UpdateNickname(ctx, uuid.MustParse("21000000-0000-4000-8000-999999999999"), "[TEST] Missing"); !errors.Is(err, domain.ErrNotFound) {
			t.Fatalf("expected ErrNotFound, got %v", err)
		}
	})

	t.Run("Delete removes existing and second Delete returns ErrNotFound", func(t *testing.T) {
		if err := credRepo.Delete(ctx, c2.ID); err != nil {
			t.Fatalf("first Delete failed: %v", err)
		}
		if err := credRepo.Delete(ctx, c2.ID); !errors.Is(err, domain.ErrNotFound) {
			t.Fatalf("expected ErrNotFound on second Delete, got %v", err)
		}
	})
}

func TestChallengeRepository_Integration(t *testing.T) {
	pool, ctx := setupIntegrationDB(t)
	userRepo := postgres.NewUserRepository(pool)
	chRepo := postgres.NewChallengeRepository(pool)
	now := time.Date(2026, 12, 30, 8, 10, 0, 0, time.UTC)

	user := domain.User{
		ID:          uuid.MustParse("30000000-0000-4000-8000-000000000001"),
		UserHandle:  []byte("[TEST]-ch-user"),
		Username:    "[TEST]-ch-user",
		DisplayName: "[TEST] Challenge User",
		Role:        domain.RoleUser,
		CreatedAt:   now.Add(-10 * time.Minute),
	}
	if err := userRepo.Create(ctx, &user); err != nil {
		t.Fatalf("create user failed: %v", err)
	}

	t.Run("ListActive returns empty non-nil slice when empty", func(t *testing.T) {
		active, err := chRepo.ListActive(ctx, now)
		if err != nil {
			t.Fatalf("ListActive failed: %v", err)
		}
		if active == nil || len(active) != 0 {
			t.Fatalf("expected empty non-nil slice, got %#v", active)
		}
	})

	t.Run("Create and ConsumeByID for nil and non-nil UserID and reject reuse", func(t *testing.T) {
		chNilUser := domain.ChallengeSession{
			ID:           uuid.MustParse("31000000-0000-4000-8000-000000000001"),
			CeremonyType: domain.CeremonyTypeAuthenticationDiscoverable,
			UserID:       nil,
			Challenge:    "[TEST]-ch-nil-user",
			SessionData:  []byte(`{"challenge":"[TEST]-1"}`),
			ExpiresAt:    now.Add(5 * time.Minute),
			CreatedAt:    now.Add(-1 * time.Minute),
		}
		chWithUser := domain.ChallengeSession{
			ID:           uuid.MustParse("31000000-0000-4000-8000-000000000002"),
			CeremonyType: domain.CeremonyTypeRegistration,
			UserID:       &user.ID,
			Challenge:    "[TEST]-ch-with-user",
			SessionData:  []byte(`{"challenge":"[TEST]-2"}`),
			ExpiresAt:    now.Add(5 * time.Minute),
			CreatedAt:    now,
		}

		for _, tc := range []domain.ChallengeSession{chNilUser, chWithUser} {
			if err := chRepo.Create(ctx, &tc); err != nil {
				t.Fatalf("Create failed: %v", err)
			}
			consumed, err := chRepo.ConsumeByID(ctx, tc.ID, now)
			if err != nil {
				t.Fatalf("ConsumeByID failed: %v", err)
			}
			consumed.ExpiresAt = consumed.ExpiresAt.UTC()
			consumed.CreatedAt = consumed.CreatedAt.UTC()
			assertJSONEqual(t, tc.SessionData, consumed.SessionData)
			want := tc
			want.SessionData = consumed.SessionData
			if !reflect.DeepEqual(*consumed, want) {
				t.Fatalf("expected %+v, got %+v", want, *consumed)
			}
			if _, err := chRepo.ConsumeByID(ctx, tc.ID, now); !errors.Is(err, domain.ErrChallengeNotFoundOrExpired) {
				t.Fatalf("expected ErrChallengeNotFoundOrExpired on reuse, got %v", err)
			}
		}
	})

	t.Run("ConsumeByID rejects boundary expires_at == now, expired, and missing", func(t *testing.T) {
		chBoundary := domain.ChallengeSession{
			ID:           uuid.MustParse("31000000-0000-4000-8000-000000000010"),
			CeremonyType: domain.CeremonyTypeStepUp,
			UserID:       &user.ID,
			Challenge:    "[TEST]-boundary",
			SessionData:  []byte(`{"step":"up"}`),
			ExpiresAt:    now,
			CreatedAt:    now.Add(-5 * time.Minute),
		}
		chExpired := domain.ChallengeSession{
			ID:           uuid.MustParse("31000000-0000-4000-8000-000000000011"),
			CeremonyType: domain.CeremonyTypeStepUp,
			UserID:       &user.ID,
			Challenge:    "[TEST]-expired",
			SessionData:  []byte(`{"step":"up"}`),
			ExpiresAt:    now.Add(-1 * time.Second),
			CreatedAt:    now.Add(-6 * time.Minute),
		}
		if err := chRepo.Create(ctx, &chBoundary); err != nil {
			t.Fatalf("Create boundary failed: %v", err)
		}
		if err := chRepo.Create(ctx, &chExpired); err != nil {
			t.Fatalf("Create expired failed: %v", err)
		}

		if _, err := chRepo.ConsumeByID(ctx, chBoundary.ID, now); !errors.Is(err, domain.ErrChallengeNotFoundOrExpired) {
			t.Fatalf("expected ErrChallengeNotFoundOrExpired for boundary, got %v", err)
		}
		if _, err := chRepo.ConsumeByID(ctx, chExpired.ID, now); !errors.Is(err, domain.ErrChallengeNotFoundOrExpired) {
			t.Fatalf("expected ErrChallengeNotFoundOrExpired for expired, got %v", err)
		}
		if _, err := chRepo.ConsumeByID(ctx, uuid.MustParse("31000000-0000-4000-8000-999999999999"), now); !errors.Is(err, domain.ErrChallengeNotFoundOrExpired) {
			t.Fatalf("expected ErrChallengeNotFoundOrExpired for missing, got %v", err)
		}
	})

	t.Run("ConsumeByID concurrent safety allows exactly 1 winner out of 16", func(t *testing.T) {
		chConcurrent := domain.ChallengeSession{
			ID:           uuid.MustParse("31000000-0000-4000-8000-000000000020"),
			CeremonyType: domain.CeremonyTypeAuthenticationUsernamed,
			UserID:       &user.ID,
			Challenge:    "[TEST]-concurrent",
			SessionData:  []byte(`{"concurrent":true}`),
			ExpiresAt:    now.Add(5 * time.Minute),
			CreatedAt:    now,
		}
		if err := chRepo.Create(ctx, &chConcurrent); err != nil {
			t.Fatalf("Create concurrent challenge failed: %v", err)
		}

		const workers = 16
		start := make(chan struct{})
		results := make(chan error, workers)

		var wg sync.WaitGroup
		wg.Add(workers)
		for range workers {
			go func() {
				defer wg.Done()
				<-start
				_, err := chRepo.ConsumeByID(ctx, chConcurrent.ID, now)
				results <- err
			}()
		}

		close(start)
		wg.Wait()
		close(results)

		successCount := 0
		rejectedCount := 0
		for err := range results {
			switch {
			case err == nil:
				successCount++
			case errors.Is(err, domain.ErrChallengeNotFoundOrExpired):
				rejectedCount++
			default:
				t.Fatalf("unexpected error in concurrent ConsumeByID: %v", err)
			}
		}

		if successCount != 1 || rejectedCount != workers-1 {
			t.Fatalf("expected 1 success and %d rejections, got %d success and %d rejections", workers-1, successCount, rejectedCount)
		}
	})

	t.Run("ListActive and DeleteExpired respect expires_at > now boundary", func(t *testing.T) {
		if _, err := pool.Exec(ctx, "TRUNCATE TABLE webauthn_challenges"); err != nil {
			t.Fatalf("truncate challenges failed: %v", err)
		}

		activeOld := domain.ChallengeSession{
			ID:           uuid.MustParse("31000000-0000-4000-8000-000000000031"),
			CeremonyType: domain.CeremonyTypeRegistration,
			UserID:       &user.ID,
			Challenge:    "[TEST]-active-old",
			SessionData:  []byte(`{"n":1}`),
			ExpiresAt:    now.Add(1 * time.Minute),
			CreatedAt:    now.Add(-2 * time.Minute),
		}
		activeNew := domain.ChallengeSession{
			ID:           uuid.MustParse("31000000-0000-4000-8000-000000000032"),
			CeremonyType: domain.CeremonyTypeRegistration,
			UserID:       &user.ID,
			Challenge:    "[TEST]-active-new",
			SessionData:  []byte(`{"n":2}`),
			ExpiresAt:    now.Add(2 * time.Minute),
			CreatedAt:    now.Add(-1 * time.Minute),
		}
		boundary := domain.ChallengeSession{
			ID:           uuid.MustParse("31000000-0000-4000-8000-000000000033"),
			CeremonyType: domain.CeremonyTypeRegistration,
			UserID:       &user.ID,
			Challenge:    "[TEST]-boundary",
			SessionData:  []byte(`{"n":3}`),
			ExpiresAt:    now,
			CreatedAt:    now,
		}
		expired := domain.ChallengeSession{
			ID:           uuid.MustParse("31000000-0000-4000-8000-000000000034"),
			CeremonyType: domain.CeremonyTypeRegistration,
			UserID:       &user.ID,
			Challenge:    "[TEST]-expired",
			SessionData:  []byte(`{"n":4}`),
			ExpiresAt:    now.Add(-1 * time.Minute),
			CreatedAt:    now,
		}

		for _, ch := range []domain.ChallengeSession{activeOld, activeNew, boundary, expired} {
			if err := chRepo.Create(ctx, &ch); err != nil {
				t.Fatalf("Create failed: %v", err)
			}
		}

		active, err := chRepo.ListActive(ctx, now)
		if err != nil {
			t.Fatalf("ListActive failed: %v", err)
		}
		if len(active) != 2 || active[0].ID != activeNew.ID || active[1].ID != activeOld.ID {
			t.Fatalf("expected [activeNew, activeOld], got %+v", active)
		}

		if err := chRepo.DeleteExpired(ctx, now); err != nil {
			t.Fatalf("DeleteExpired failed: %v", err)
		}

		var totalCount int
		if err := pool.QueryRow(ctx, "SELECT COUNT(*) FROM webauthn_challenges").Scan(&totalCount); err != nil {
			t.Fatalf("count challenges failed: %v", err)
		}
		if totalCount != 2 {
			t.Fatalf("expected 2 active challenges remaining, got %d", totalCount)
		}
	})
}

func TestAuthEventRepository_Integration(t *testing.T) {
	pool, ctx := setupIntegrationDB(t)
	repo := postgres.NewAuthEventRepository(pool)
	now := time.Date(2026, 12, 30, 8, 20, 0, 0, time.UTC)

	t.Run("ListRecent returns empty non-nil slice when empty", func(t *testing.T) {
		events, err := repo.ListRecent(ctx, 10)
		if err != nil {
			t.Fatalf("ListRecent failed: %v", err)
		}
		if events == nil || len(events) != 0 {
			t.Fatalf("expected empty non-nil slice, got %#v", events)
		}
	})

	t.Run("ListRecent rejects non-positive limit with ErrInvalidInput", func(t *testing.T) {
		for _, limit := range []int{0, -1} {
			if _, err := repo.ListRecent(ctx, limit); !errors.Is(err, domain.ErrInvalidInput) {
				t.Fatalf("expected ErrInvalidInput for limit=%d, got %v", limit, err)
			}
		}
	})

	userID := uuid.MustParse("40000000-0000-4000-8000-000000000001")
	errMsg := "[TEST] invalid signature"

	evSuccess := domain.AuthEvent{
		ID:             uuid.MustParse("41000000-0000-4000-8000-000000000001"),
		EventType:      "register_finish",
		UserID:         &userID,
		CredentialID:   []byte("[TEST]-ev-cred"),
		Status:         domain.AuthEventStatusSuccess,
		ErrorMessage:   nil,
		CeremonyDetail: []byte(`{"up":true}`),
		CreatedAt:      now.Add(-2 * time.Minute),
	}
	evFailure := domain.AuthEvent{
		ID:             uuid.MustParse("41000000-0000-4000-8000-000000000002"),
		EventType:      "login_finish",
		UserID:         nil,
		CredentialID:   nil,
		Status:         domain.AuthEventStatusFailure,
		ErrorMessage:   &errMsg,
		CeremonyDetail: []byte(`{"uv":false}`),
		CreatedAt:      now.Add(-1 * time.Minute),
	}
	evNewest := domain.AuthEvent{
		ID:             uuid.MustParse("41000000-0000-4000-8000-000000000003"),
		EventType:      "login_finish",
		UserID:         &userID,
		CredentialID:   []byte("[TEST]-ev-cred"),
		Status:         domain.AuthEventStatusSuccess,
		ErrorMessage:   nil,
		CeremonyDetail: []byte(`{"uv":true}`),
		CreatedAt:      now,
	}

	for _, ev := range []domain.AuthEvent{evSuccess, evFailure, evNewest} {
		if err := repo.Record(ctx, &ev); err != nil {
			t.Fatalf("Record failed: %v", err)
		}
	}

	events, err := repo.ListRecent(ctx, 2)
	if err != nil {
		t.Fatalf("ListRecent failed: %v", err)
	}
	if len(events) != 2 {
		t.Fatalf("expected 2 events, got %d", len(events))
	}
	events[0].CreatedAt = events[0].CreatedAt.UTC()
	events[1].CreatedAt = events[1].CreatedAt.UTC()
	assertJSONEqual(t, evNewest.CeremonyDetail, events[0].CeremonyDetail)
	assertJSONEqual(t, evFailure.CeremonyDetail, events[1].CeremonyDetail)
	wantNewest := evNewest
	wantNewest.CeremonyDetail = events[0].CeremonyDetail
	wantFailure := evFailure
	wantFailure.CeremonyDetail = events[1].CeremonyDetail
	if !reflect.DeepEqual(events[0], wantNewest) || !reflect.DeepEqual(events[1], wantFailure) {
		t.Fatalf("unexpected events order/content: %+v", events)
	}
	if events[1].UserID != nil || events[1].CredentialID != nil {
		t.Fatalf("expected nil UserID and CredentialID for failure event, got UserID=%v CredentialID=%#v", events[1].UserID, events[1].CredentialID)
	}
}

func TestSessionRepository_Integration(t *testing.T) {
	pool, ctx := setupIntegrationDB(t)
	userRepo := postgres.NewUserRepository(pool)
	sessRepo := postgres.NewSessionRepository(pool)
	now := time.Date(2026, 12, 30, 8, 30, 0, 0, time.UTC)

	user := domain.User{
		ID:          uuid.MustParse("50000000-0000-4000-8000-000000000001"),
		UserHandle:  []byte("[TEST]-sess-user"),
		Username:    "[TEST]-sess-user",
		DisplayName: "[TEST] Session User",
		Role:        domain.RoleUser,
		CreatedAt:   now.Add(-10 * time.Minute),
	}
	if err := userRepo.Create(ctx, &user); err != nil {
		t.Fatalf("create user failed: %v", err)
	}

	t.Run("ListActive returns empty non-nil slice when empty", func(t *testing.T) {
		active, err := sessRepo.ListActive(ctx, now)
		if err != nil {
			t.Fatalf("ListActive failed: %v", err)
		}
		if active == nil || len(active) != 0 {
			t.Fatalf("expected empty non-nil slice, got %#v", active)
		}
	})

	sValidOld := domain.Session{
		ID:           uuid.MustParse("51000000-0000-4000-8000-000000000001"),
		UserID:       user.ID,
		CredentialID: []byte("[TEST]-sess-cred-1"),
		AMR:          []string{"fido2"},
		ExpiresAt:    now.Add(10 * time.Minute),
		CreatedAt:    now.Add(-2 * time.Minute),
	}
	sValidNew := domain.Session{
		ID:           uuid.MustParse("51000000-0000-4000-8000-000000000002"),
		UserID:       user.ID,
		CredentialID: []byte("[TEST]-sess-cred-2"),
		AMR:          []string{"fido2", "uv"},
		ExpiresAt:    now.Add(20 * time.Minute),
		CreatedAt:    now.Add(-1 * time.Minute),
	}
	sBoundary := domain.Session{
		ID:           uuid.MustParse("51000000-0000-4000-8000-000000000003"),
		UserID:       user.ID,
		CredentialID: []byte("[TEST]-sess-cred-3"),
		AMR:          []string{"fido2"},
		ExpiresAt:    now,
		CreatedAt:    now,
	}
	sExpired := domain.Session{
		ID:           uuid.MustParse("51000000-0000-4000-8000-000000000004"),
		UserID:       user.ID,
		CredentialID: []byte("[TEST]-sess-cred-4"),
		AMR:          []string{"fido2"},
		ExpiresAt:    now.Add(-1 * time.Second),
		CreatedAt:    now,
	}

	for _, s := range []domain.Session{sValidOld, sValidNew, sBoundary, sExpired} {
		if err := sessRepo.Create(ctx, &s); err != nil {
			t.Fatalf("Create session failed: %v", err)
		}
	}

	t.Run("FindValidByID returns active session and rejects boundary, expired, or missing", func(t *testing.T) {
		got, err := sessRepo.FindValidByID(ctx, sValidNew.ID, now)
		if err != nil {
			t.Fatalf("FindValidByID failed: %v", err)
		}
		got.ExpiresAt = got.ExpiresAt.UTC()
		got.CreatedAt = got.CreatedAt.UTC()
		if !reflect.DeepEqual(*got, sValidNew) {
			t.Fatalf("expected %+v, got %+v", sValidNew, *got)
		}

		for _, id := range []uuid.UUID{
			sBoundary.ID,
			sExpired.ID,
			uuid.MustParse("51000000-0000-4000-8000-999999999999"),
		} {
			if _, err := sessRepo.FindValidByID(ctx, id, now); !errors.Is(err, domain.ErrNotFound) {
				t.Fatalf("expected ErrNotFound for id=%s, got %v", id, err)
			}
		}
	})

	t.Run("ListActive returns only active sessions ordered by created_at DESC, id DESC", func(t *testing.T) {
		active, err := sessRepo.ListActive(ctx, now)
		if err != nil {
			t.Fatalf("ListActive failed: %v", err)
		}
		if len(active) != 2 || active[0].ID != sValidNew.ID || active[1].ID != sValidOld.ID {
			t.Fatalf("expected [sValidNew, sValidOld], got %+v", active)
		}
	})

	t.Run("Delete removes existing session and second Delete returns ErrNotFound", func(t *testing.T) {
		if err := sessRepo.Delete(ctx, sValidOld.ID); err != nil {
			t.Fatalf("first Delete failed: %v", err)
		}
		if err := sessRepo.Delete(ctx, sValidOld.ID); !errors.Is(err, domain.ErrNotFound) {
			t.Fatalf("expected ErrNotFound on second Delete, got %v", err)
		}
	})
}

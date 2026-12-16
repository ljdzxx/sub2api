//go:build unit

package service

import (
	"context"
	"errors"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/stretchr/testify/require"
)

type groupRepoStubForTransfer struct {
	GroupRepository
	groups map[int64]*Group
}

func (s *groupRepoStubForTransfer) GetByID(_ context.Context, id int64) (*Group, error) {
	g, ok := s.groups[id]
	if !ok || g == nil {
		return nil, ErrGroupNotFound
	}
	clone := *g
	return &clone, nil
}

type apiKeyRepoStubForTransfer struct {
	APIKeyRepository
	transferKeys            []string
	transferAffectedUserIDs []int64
	transferMigratedCount   int64
	transferErr             error

	gotSourceID        int64
	gotTargetID        int64
	gotRemoveSource    bool
	gotGrantTargetAll  bool
	transferCallCount  int
	keysByUserID       map[int64][]string
	listKeysByUserErr  error
}

func (s *apiKeyRepoStubForTransfer) TransferGroupAPIKeys(
	_ context.Context,
	sourceGroupID, targetGroupID int64,
	removeSourceAllowedGroup bool,
	grantTargetToAllOwners bool,
) ([]string, []int64, int64, error) {
	s.transferCallCount++
	s.gotSourceID = sourceGroupID
	s.gotTargetID = targetGroupID
	s.gotRemoveSource = removeSourceAllowedGroup
	s.gotGrantTargetAll = grantTargetToAllOwners
	if s.transferErr != nil {
		return nil, nil, 0, s.transferErr
	}
	return s.transferKeys, s.transferAffectedUserIDs, s.transferMigratedCount, nil
}

func (s *apiKeyRepoStubForTransfer) ListKeysByUserID(_ context.Context, userID int64) ([]string, error) {
	if s.listKeysByUserErr != nil {
		return nil, s.listKeysByUserErr
	}
	return s.keysByUserID[userID], nil
}

type authCacheInvalidatorStubForTransfer struct {
	invalidatedKeys []string
}

func (s *authCacheInvalidatorStubForTransfer) InvalidateAuthCacheByKey(_ context.Context, key string) {
	s.invalidatedKeys = append(s.invalidatedKeys, key)
}
func (s *authCacheInvalidatorStubForTransfer) InvalidateAuthCacheByUserID(context.Context, int64) {}
func (s *authCacheInvalidatorStubForTransfer) InvalidateAuthCacheByGroupID(context.Context, int64) {
}

func TestTransferGroupAPIKeys_ValidationErrors(t *testing.T) {
	groups := map[int64]*Group{
		1: {ID: 1, Name: "src-openai", Platform: PlatformOpenAI, Status: StatusActive, SubscriptionType: SubscriptionTypeStandard},
		2: {ID: 2, Name: "dst-inactive", Platform: PlatformOpenAI, Status: StatusDisabled, SubscriptionType: SubscriptionTypeStandard},
		3: {ID: 3, Name: "dst-sub", Platform: PlatformOpenAI, Status: StatusActive, SubscriptionType: SubscriptionTypeSubscription},
		4: {ID: 4, Name: "dst-claude", Platform: PlatformAnthropic, Status: StatusActive, SubscriptionType: SubscriptionTypeStandard},
		5: {ID: 5, Name: "dst-valid", Platform: PlatformOpenAI, Status: StatusActive, SubscriptionType: SubscriptionTypeStandard},
	}

	apiKeyRepo := &apiKeyRepoStubForTransfer{}
	svc := &adminServiceImpl{
		groupRepo:  &groupRepoStubForTransfer{groups: groups},
		apiKeyRepo: apiKeyRepo,
	}

	t.Run("rejects simple mode", func(t *testing.T) {
		simpleSvc := &adminServiceImpl{
			cfg:        &config.Config{RunMode: config.RunModeSimple},
			groupRepo:  &groupRepoStubForTransfer{groups: groups},
			apiKeyRepo: apiKeyRepo,
		}
		_, err := simpleSvc.TransferGroupAPIKeys(context.Background(), 1, 5)
		require.Error(t, err)
		require.Equal(t, "SIMPLE_MODE_OPERATION_UNSUPPORTED", infraerrors.Reason(err))
	})

	t.Run("rejects non-positive IDs", func(t *testing.T) {
		_, err := svc.TransferGroupAPIKeys(context.Background(), 0, 5)
		require.Equal(t, "INVALID_GROUP_ID", infraerrors.Reason(err))
		_, err = svc.TransferGroupAPIKeys(context.Background(), 1, -2)
		require.Equal(t, "INVALID_GROUP_ID", infraerrors.Reason(err))
	})

	t.Run("rejects same group", func(t *testing.T) {
		_, err := svc.TransferGroupAPIKeys(context.Background(), 1, 1)
		require.Equal(t, "SAME_GROUP", infraerrors.Reason(err))
	})

	t.Run("rejects missing source or target group", func(t *testing.T) {
		_, err := svc.TransferGroupAPIKeys(context.Background(), 999, 5)
		require.ErrorIs(t, err, ErrGroupNotFound)
		_, err = svc.TransferGroupAPIKeys(context.Background(), 1, 999)
		require.ErrorIs(t, err, ErrGroupNotFound)
	})

	t.Run("rejects inactive target group", func(t *testing.T) {
		_, err := svc.TransferGroupAPIKeys(context.Background(), 1, 2)
		require.Equal(t, "GROUP_NOT_ACTIVE", infraerrors.Reason(err))
	})

	t.Run("rejects subscription target group", func(t *testing.T) {
		_, err := svc.TransferGroupAPIKeys(context.Background(), 1, 3)
		require.Equal(t, "GROUP_IS_SUBSCRIPTION", infraerrors.Reason(err))
	})

	t.Run("rejects cross-platform transfer", func(t *testing.T) {
		_, err := svc.TransferGroupAPIKeys(context.Background(), 1, 4)
		require.Equal(t, "GROUP_PLATFORM_MISMATCH", infraerrors.Reason(err))
	})

	require.Zero(t, apiKeyRepo.transferCallCount)
}

func TestTransferGroupAPIKeys_PublicToPublic_InvalidatesMigratedKeys(t *testing.T) {
	groups := map[int64]*Group{
		10: {ID: 10, Name: "src-inactive", Platform: PlatformOpenAI, Status: StatusDisabled, IsExclusive: false, SubscriptionType: SubscriptionTypeStandard},
		20: {ID: 20, Name: "dst-public", Platform: PlatformOpenAI, Status: StatusActive, IsExclusive: false, SubscriptionType: SubscriptionTypeStandard},
	}
	apiKeyRepo := &apiKeyRepoStubForTransfer{
		transferKeys:            []string{"sk-1", "sk-2"},
		transferAffectedUserIDs: []int64{101, 102},
		transferMigratedCount:   2,
	}
	cacheStub := &authCacheInvalidatorStubForTransfer{}
	svc := &adminServiceImpl{
		groupRepo:            &groupRepoStubForTransfer{groups: groups},
		apiKeyRepo:           apiKeyRepo,
		authCacheInvalidator: cacheStub,
	}

	res, err := svc.TransferGroupAPIKeys(context.Background(), 10, 20)
	require.NoError(t, err)
	require.Equal(t, int64(2), res.MigratedKeys)
	require.Equal(t, int64(2), res.AffectedUsers)
	require.False(t, apiKeyRepo.gotRemoveSource)
	require.False(t, apiKeyRepo.gotGrantTargetAll)
	require.ElementsMatch(t, []string{"sk-1", "sk-2"}, cacheStub.invalidatedKeys)
}

func TestTransferGroupAPIKeys_ExclusiveSourceToExclusiveTarget_SyncsPermissionsAndInvalidatesUserKeys(t *testing.T) {
	groups := map[int64]*Group{
		10: {ID: 10, Name: "src-ex", Platform: PlatformAnthropic, Status: StatusActive, IsExclusive: true, SubscriptionType: SubscriptionTypeStandard},
		20: {ID: 20, Name: "dst-ex", Platform: PlatformAnthropic, Status: StatusActive, IsExclusive: true, SubscriptionType: SubscriptionTypeStandard},
	}
	apiKeyRepo := &apiKeyRepoStubForTransfer{
		transferKeys:            []string{"sk-migrated-1"},
		transferAffectedUserIDs: []int64{201},
		transferMigratedCount:   1,
		keysByUserID: map[int64][]string{
			201: {"sk-migrated-1", "sk-other-key"},
		},
	}
	cacheStub := &authCacheInvalidatorStubForTransfer{}
	svc := &adminServiceImpl{
		groupRepo:            &groupRepoStubForTransfer{groups: groups},
		apiKeyRepo:           apiKeyRepo,
		authCacheInvalidator: cacheStub,
	}

	res, err := svc.TransferGroupAPIKeys(context.Background(), 10, 20)
	require.NoError(t, err)
	require.Equal(t, int64(1), res.MigratedKeys)
	require.Equal(t, int64(1), res.AffectedUsers)
	require.True(t, apiKeyRepo.gotRemoveSource)
	require.True(t, apiKeyRepo.gotGrantTargetAll)
	require.ElementsMatch(t, []string{"sk-migrated-1", "sk-other-key"}, cacheStub.invalidatedKeys)
}

func TestTransferGroupAPIKeys_RepoErrorPropagates(t *testing.T) {
	groups := map[int64]*Group{
		10: {ID: 10, Name: "src", Platform: PlatformOpenAI, Status: StatusActive, SubscriptionType: SubscriptionTypeStandard},
		20: {ID: 20, Name: "dst", Platform: PlatformOpenAI, Status: StatusActive, SubscriptionType: SubscriptionTypeStandard},
	}
	apiKeyRepo := &apiKeyRepoStubForTransfer{
		transferErr: errors.New("db failure"),
	}
	svc := &adminServiceImpl{
		groupRepo:  &groupRepoStubForTransfer{groups: groups},
		apiKeyRepo: apiKeyRepo,
	}

	_, err := svc.TransferGroupAPIKeys(context.Background(), 10, 20)
	require.ErrorContains(t, err, "db failure")
}

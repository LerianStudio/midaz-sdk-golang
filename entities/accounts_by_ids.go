package entities

import (
	"context"

	"github.com/LerianStudio/midaz-sdk-golang/v6/internal/genledger"
	"github.com/LerianStudio/midaz-sdk-golang/v6/models"
	sdkerrors "github.com/LerianStudio/midaz-sdk-golang/v6/pkg/errors"
)

// ListByIDs reads the accounts with the given IDs in one response (Midaz 4.7.0
// and later). It sends ids alone; the server refuses page, limit and metadata
// beside it, answers every ID at once and keeps its own list order.
func (f *accountsFacade) ListByIDs(ctx context.Context, orgID, ledgerID string, ids []string) (*models.ListResponse[models.Account], error) {
	const operation = "Accounts.ListByIDs"

	if err := requirePathIDs(operation, "orgID", orgID, "ledgerID", ledgerID); err != nil {
		return nil, err
	}

	if len(ids) == 0 {
		return nil, sdkerrors.NewValidationError(operation, "ids must not be empty", nil)
	}

	//nolint:bodyclose // readList drains and closes the body via readRawResponse.
	resp, err := f.ledger.ListAccounts(ctx, orgID, ledgerID, &genledger.ListAccountsParams{Ids: &ids})

	return readList[models.Account](operation, resp, err)
}

// ListByIDs reads the accounts with the given IDs in one response (Midaz 4.7.0
// and later). It sends only ids: the server refuses page, limit and metadata
// beside it, answers every ID at once and keeps its own list order.
func (f *accountsV2Facade) ListByIDs(ctx context.Context, orgID, ledgerID string, ids []string) (*models.ListResponse[models.Account], error) {
	const operation = "V2.Accounts.ListByIDs"

	if err := requirePathIDs(operation, "orgID", orgID, "ledgerID", ledgerID); err != nil {
		return nil, err
	}

	if len(ids) == 0 {
		return nil, sdkerrors.NewValidationError(operation, "ids must not be empty", nil)
	}

	//nolint:bodyclose // readList drains and closes the body via readRawResponse.
	resp, err := f.ledger.ListAccountsV2(ctx, orgID, ledgerID, &genledger.ListAccountsV2Params{Ids: &ids})

	return readList[models.Account](operation, resp, err)
}

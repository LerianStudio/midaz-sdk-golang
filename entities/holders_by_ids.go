package entities

import (
	"context"
	"fmt"
	"strings"

	"github.com/LerianStudio/midaz-sdk-golang/v6/internal/genledger"
	"github.com/LerianStudio/midaz-sdk-golang/v6/models"
	sdkerrors "github.com/LerianStudio/midaz-sdk-golang/v6/pkg/errors"
)

// maxHolderIDsPerList is the most holder IDs one ListByIDs call sends: the
// server refuses more than 100 ids with 0082.
const maxHolderIDsPerList = 100

// ListByIDs reads the holders with the given IDs in one response (Midaz 4.7.0
// and later). It sends only ids, comma-separated as given: the server refuses
// page, limit and metadata beside it, answers every ID at once and keeps its
// own list order. An empty list and more than 100 IDs are refused locally,
// unlike Accounts.ListByIDs, which leaves the upper bound to the server; the
// format of each ID is left to the server. An older server may ignore ids and
// answer the unfiltered list. It is a separate method, not a filter of
// HoldersListOpts.
func (f *holdersFacade) ListByIDs(ctx context.Context, orgID string, ids []string) (*models.ListResponse[models.Holder], error) {
	const operation = "Holders.ListByIDs"

	if err := requirePathIDs(operation, "orgID", orgID); err != nil {
		return nil, err
	}

	if len(ids) == 0 {
		return nil, sdkerrors.NewValidationError(operation, "ids must not be empty", nil)
	}

	if len(ids) > maxHolderIDsPerList {
		return nil, sdkerrors.NewValidationError(operation,
			fmt.Sprintf("ids carries %d IDs, at most %d are allowed", len(ids), maxHolderIDsPerList), nil)
	}

	joined := strings.Join(ids, ",")

	//nolint:bodyclose // readList drains and closes the body via readRawResponse.
	resp, err := f.ledger.ListHoldersV2(ctx, orgID, &genledger.ListHoldersV2Params{Ids: &joined})

	return readList[models.Holder](operation, resp, err)
}

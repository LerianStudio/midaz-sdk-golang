// Copyright 2025 Lerian Studio
// SPDX-License-Identifier: Elastic-2.0

package models

import (
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/LerianStudio/midaz-sdk-golang/v6/pkg/validation"
)

// FeePackage is a fee-package definition returned by the ledger fee endpoints.
// It mirrors the Midaz FeePackage read shape.
//
// Money is string, never float: MinimumAmount, MaximumAmount, and every fee
// calculation Value ride the wire as JSON strings and are modeled as string so
// a value like 0.333333333333333333 survives with no precision loss.
//
// MetadataSelector holds the metadata pairs a transaction must all carry, each
// as a string equal to the value, for the package to apply. Midaz returns it
// from v4.2.0; it is nil on older ledgers and on packages with no selector.
type FeePackage struct {
	ID               string            `json:"id"`
	FeeGroupLabel    string            `json:"feeGroupLabel"`
	Description      *string           `json:"description"`
	SegmentID        string            `json:"segmentId"`
	LedgerID         string            `json:"ledgerId"`
	TransactionRoute *string           `json:"transactionRoute"`
	MetadataSelector map[string]string `json:"metadataSelector"`
	MinimumAmount    string            `json:"minimumAmount"`
	MaximumAmount    string            `json:"maximumAmount"`
	WaivedAccounts   *[]string         `json:"waivedAccounts"`
	Fees             map[string]Fee    `json:"fees"`
	Enable           *bool             `json:"enable"`
	CreatedAt        time.Time         `json:"createdAt"`
	UpdatedAt        time.Time         `json:"updatedAt"`
	DeletedAt        *time.Time        `json:"deletedAt"`

	// Rounding is the rounding of every fee the package charges. Midaz returns
	// it from v4.6.0, only on a package that has one; nil means the package
	// charges unrounded amounts (or the ledger is older), which is distinct from
	// a rounding of scale zero.
	Rounding *FeeRounding `json:"rounding,omitempty"`
}

// Fee is a single fee rule within a fee package. It mirrors the generated
// genledger.Fee read shape.
type Fee struct {
	CalculationModel FeeCalculationModel `json:"calculationModel"`
	CreditAccount    string              `json:"creditAccount"`
	FeeLabel         string              `json:"feeLabel"`
	IsDeductibleFrom *bool               `json:"isDeductibleFrom"`
	Priority         *int64              `json:"priority,omitempty"`
	ReferenceAmount  string              `json:"referenceAmount"`

	// RouteFrom and RouteTo are the operation routes of the debit and credit legs. On update, nil and "" keep the
	// stored route (WithoutFeeRouteFrom and WithoutFeeRouteTo on UpdatePackageInput clear it). A Fee with only
	// an empty route is refused with 400 0183; before Midaz 4.9.0 it removed the fee.
	RouteFrom *string `json:"routeFrom,omitempty"`
	RouteTo   *string `json:"routeTo,omitempty"`

	// Deferrable marks the fee as deferrable: on a /v2 direct transaction, the
	// share of the fee the payer cannot fund opens a fee debt instead of
	// refusing the transaction. It applies to /v2 direct transactions only.
	//
	// Nil omits the key, so the body is the same as before the field existed.
	// On create, nil leaves the fee not deferrable. On update
	// (UpdatePackageInput.WithFees), nil keeps the stored value, and true or
	// false turns deferral on or off. The server refuses a fee that is both
	// deductible (IsDeductibleFrom true) and deferrable with 422 and code 0530,
	// on create and on update, where it checks the sent fee against the stored
	// one; the SDK does not check it locally.
	//
	// On read, the server returns it on every fee (false when the fee is not
	// deferrable), so a fee read and sent back on update carries the stored
	// value. Nil on read means the server sent no key, which is distinct from
	// false.
	Deferrable *bool `json:"deferrable,omitempty"`
}

// FeeCalculationModel describes how a fee is computed. It mirrors the generated
// genledger.FeeCalculationModel read shape.
type FeeCalculationModel struct {
	ApplicationRule string        `json:"applicationRule"`
	Calculations    []Calculation `json:"calculations"`
}

// Calculation is one calculation entry. Value is a money-adjacent amount and
// rides the wire as a string, never a float.
type Calculation struct {
	Type  string `json:"type"`
	Value string `json:"value"`
}

// CreatePackageInput is the payload for creating a fee package. It is FLAT and
// byte-for-byte with the server DTO
// (components/ledger/pkg/feeshared/model/create_package_input.go): MinAmount and
// MaxAmount serialize as "minimumAmount"/"maximumAmount", Fee as "fees", and
// Enable is a required pointer.
//
// The ledger is NOT part of this payload — it travels only as a path segment and
// is the sole ledger authority. The server schema is closed
// (additionalProperties: false), so a body carrying ledgerId is rejected.
type CreatePackageInput struct {
	FeeGroupLabel    string         `json:"feeGroupLabel"`
	Description      *string        `json:"description,omitempty"`
	SegmentID        *string        `json:"segmentId"`
	TransactionRoute *string        `json:"transactionRoute,omitempty"`
	MinAmount        string         `json:"minimumAmount"`
	MaxAmount        string         `json:"maximumAmount"`
	WaivedAccounts   *[]string      `json:"waivedAccounts,omitempty"`
	Fee              map[string]Fee `json:"fees"`
	Enable           *bool          `json:"enable"`

	// Rounding sets the rounding of every fee the package charges. Nil omits
	// the key, so the package charges unrounded amounts and the body is the
	// same as before the field existed. Requires Midaz 4.6.0 or later.
	Rounding *FeeRounding `json:"rounding,omitempty"`
}

// NewCreatePackageInput builds a fee-package create payload with the required
// fields set. The ledger comes from the facade call's path argument, not from
// this payload. Enable is required by the server and defaults to false; set it
// explicitly with WithEnable.
func NewCreatePackageInput(feeGroupLabel, minAmount, maxAmount string, fees map[string]Fee) *CreatePackageInput {
	return &CreatePackageInput{
		FeeGroupLabel: feeGroupLabel,
		MinAmount:     minAmount,
		MaxAmount:     maxAmount,
		Fee:           fees,
	}
}

// WithDescription sets the optional package description.
func (input *CreatePackageInput) WithDescription(description string) *CreatePackageInput {
	if input == nil {
		return nil
	}

	input.Description = &description

	return input
}

// WithSegmentID sets the optional segment filter.
func (input *CreatePackageInput) WithSegmentID(segmentID string) *CreatePackageInput {
	if input == nil {
		return nil
	}

	input.SegmentID = &segmentID

	return input
}

// WithTransactionRoute sets the optional transaction route.
func (input *CreatePackageInput) WithTransactionRoute(route string) *CreatePackageInput {
	if input == nil {
		return nil
	}

	input.TransactionRoute = &route

	return input
}

// WithWaivedAccounts sets the accounts exempt from the package fees.
func (input *CreatePackageInput) WithWaivedAccounts(accounts ...string) *CreatePackageInput {
	if input == nil {
		return nil
	}

	clone := append([]string(nil), accounts...)
	input.WaivedAccounts = &clone

	return input
}

// WithEnable sets the required enable flag.
func (input *CreatePackageInput) WithEnable(enable bool) *CreatePackageInput {
	if input == nil {
		return nil
	}

	input.Enable = &enable

	return input
}

// WithRounding sets the rounding of every fee the package charges. Requires
// Midaz 4.6.0 or later.
func (input *CreatePackageInput) WithRounding(rounding FeeRounding) *CreatePackageInput {
	if input == nil {
		return nil
	}

	input.Rounding = &rounding

	return input
}

// Validate enforces SDK-side preconditions on the create payload: the required
// scalar fields, at least one fee, and, when set, the rounding scale and mode.
func (input *CreatePackageInput) Validate() error {
	if input == nil {
		return errors.New("input cannot be nil")
	}

	var errs validation.FieldErrors

	if strings.TrimSpace(input.FeeGroupLabel) == "" {
		errs.Append("feeGroupLabel", "is required")
	}

	if strings.TrimSpace(input.MinAmount) == "" {
		errs.Append("minimumAmount", "is required")
	}

	if strings.TrimSpace(input.MaxAmount) == "" {
		errs.Append("maximumAmount", "is required")
	}

	if len(input.Fee) == 0 {
		errs.Append("fees", "at least one fee is required")
	}

	if input.Enable == nil {
		errs.Append("enable", "is required")
	}

	if input.Rounding != nil {
		validateFeeRounding(&errs, *input.Rounding)
	}

	// The server create-package handler runs go-playground ValidateStruct on the
	// bound body, and Fee carries validate:"...,dive" (create_package_input.go +
	// feeshared/model/package.go): each inner Fee's struct tags are enforced at the
	// wire, so an incomplete inner fee is an HTTP 400. Mirror that gate here so a
	// caller gets client-side signal instead of a round-trip rejection. This is a
	// PATCH-partial exemption: UpdatePackageInput deliberately does not dive.
	for key, fee := range input.Fee {
		validateFee(&errs, key, fee)
	}

	return errs.OrNil()
}

// validateFee mirrors the server-side struct-tag constraints on a single inner
// Fee (feeshared/model/package.go: Fee + CalculationModel + Calculation) that the
// create-package handler enforces via dive. Keys are namespaced as
// fees[<key>].<field> so the caller can locate the offending fee.
func validateFee(errs *validation.FieldErrors, key string, fee Fee) {
	prefix := "fees[" + key + "]"

	if strings.TrimSpace(fee.FeeLabel) == "" {
		errs.Append(prefix+".feeLabel", "is required")
	}

	// SDK models CalculationModel as a value (not a *pointer like the server), so
	// the server's "required non-nil pointer" maps to a non-zero model here: an
	// empty applicationRule with no calculations is the SDK equivalent of a missing
	// model and is what a nil server pointer would reject.
	if fee.CalculationModel.ApplicationRule == "" && len(fee.CalculationModel.Calculations) == 0 {
		errs.Append(prefix+".calculationModel", "is required")
	} else {
		validateCalculationModel(errs, prefix, fee.CalculationModel)
	}

	switch fee.ReferenceAmount {
	case "originalAmount", "afterFeesAmount":
	default:
		errs.Append(prefix+".referenceAmount", "must be one of: originalAmount, afterFeesAmount")
	}

	if fee.IsDeductibleFrom == nil {
		errs.Append(prefix+".isDeductibleFrom", "is required")
	}

	if strings.TrimSpace(fee.CreditAccount) == "" {
		errs.Append(prefix+".creditAccount", "is required")
	}

	if fee.Priority != nil && *fee.Priority < 0 {
		errs.Append(prefix+".priority", "must be greater than or equal to 0")
	}
}

// validateCalculationModel mirrors the server CalculationModel + Calculation tags:
// applicationRule is a oneof, each calculation type is a oneof, and each value is
// required.
func validateCalculationModel(errs *validation.FieldErrors, prefix string, model FeeCalculationModel) {
	switch model.ApplicationRule {
	case "maxBetweenTypes", "flatFee", "percentual":
	default:
		errs.Append(prefix+".calculationModel.applicationRule", "must be one of: maxBetweenTypes, flatFee, percentual")
	}

	for i, calc := range model.Calculations {
		calcPrefix := prefix + ".calculationModel.calculations[" + strconv.Itoa(i) + "]"

		switch calc.Type {
		case "percentage", "flat":
		default:
			errs.Append(calcPrefix+".type", "must be one of: percentage, flat")
		}

		if strings.TrimSpace(calc.Value) == "" {
			errs.Append(calcPrefix+".value", "is required")
		}
	}
}

// UpdatePackageInput is the PATCH payload for a fee package. MarshalJSON emits
// only the fields that were set (omit-unset), so an unchanged field is never
// clobbered server-side.
type UpdatePackageInput struct {
	FeeGroupLabel    *string        `json:"-"`
	Description      *string        `json:"-"`
	SegmentID        *string        `json:"-"`
	TransactionRoute *string        `json:"-"`
	MinAmount        *string        `json:"-"`
	MaxAmount        *string        `json:"-"`
	WaivedAccounts   *[]string      `json:"-"`
	Fee              map[string]Fee `json:"-"`
	Enable           *bool          `json:"-"`

	// Rounding replaces the stored rounding whole. An update cannot remove a
	// stored rounding. Requires Midaz 4.6.0 or later.
	Rounding *FeeRounding `json:"-"`

	// ClearDescription clears the stored description: the update sends
	// "description": null (Midaz 4.7.0 and later). It counts as a change, and
	// Validate refuses it together with Description. Use WithoutDescription to
	// set it. An empty Description is not a clear: it is still sent as "", which
	// the server refuses on its own with 400 0183.
	ClearDescription bool `json:"-"`

	// ClearFeeRouteFrom and ClearFeeRouteTo hold the keys of the fees whose stored debit or credit route the
	// update clears (Midaz 4.9.0 and later). Use WithoutFeeRouteFrom and WithoutFeeRouteTo to fill them.
	ClearFeeRouteFrom []string `json:"-"`
	ClearFeeRouteTo   []string `json:"-"`
}

// NewUpdatePackageInput builds an empty fee-package update payload.
func NewUpdatePackageInput() *UpdatePackageInput {
	return &UpdatePackageInput{}
}

// WithFeeGroupLabel sets the fee-group label for update.
func (input *UpdatePackageInput) WithFeeGroupLabel(label string) *UpdatePackageInput {
	if input == nil {
		return nil
	}

	input.FeeGroupLabel = &label

	return input
}

// WithDescription sets the description for update.
func (input *UpdatePackageInput) WithDescription(description string) *UpdatePackageInput {
	if input == nil {
		return nil
	}

	input.Description = &description

	return input
}

// WithSegmentID sets the segment filter for update.
func (input *UpdatePackageInput) WithSegmentID(segmentID string) *UpdatePackageInput {
	if input == nil {
		return nil
	}

	input.SegmentID = &segmentID

	return input
}

// WithTransactionRoute sets the transaction route for update.
func (input *UpdatePackageInput) WithTransactionRoute(route string) *UpdatePackageInput {
	if input == nil {
		return nil
	}

	input.TransactionRoute = &route

	return input
}

// WithMinAmount sets the minimum amount for update.
func (input *UpdatePackageInput) WithMinAmount(amount string) *UpdatePackageInput {
	if input == nil {
		return nil
	}

	input.MinAmount = &amount

	return input
}

// WithMaxAmount sets the maximum amount for update.
func (input *UpdatePackageInput) WithMaxAmount(amount string) *UpdatePackageInput {
	if input == nil {
		return nil
	}

	input.MaxAmount = &amount

	return input
}

// WithWaivedAccounts sets the waived accounts for update.
func (input *UpdatePackageInput) WithWaivedAccounts(accounts ...string) *UpdatePackageInput {
	if input == nil {
		return nil
	}

	clone := append([]string(nil), accounts...)
	input.WaivedAccounts = &clone

	return input
}

// WithFees sets the fee map for update. Under a stored key, a Fee changes only the fields it sets, and the
// zero Fee removes the fee. From Midaz 4.9.0 any other Fee that sets nothing is refused with 400 0183, and
// Calculations sent without ApplicationRule must fit the stored rule.
func (input *UpdatePackageInput) WithFees(fees map[string]Fee) *UpdatePackageInput {
	if input == nil {
		return nil
	}

	input.Fee = fees

	return input
}

// WithEnable sets the enable flag for update.
func (input *UpdatePackageInput) WithEnable(enable bool) *UpdatePackageInput {
	if input == nil {
		return nil
	}

	input.Enable = &enable

	return input
}

// WithRounding replaces the stored rounding whole. Requires Midaz 4.6.0 or
// later.
func (input *UpdatePackageInput) WithRounding(rounding FeeRounding) *UpdatePackageInput {
	if input == nil {
		return nil
	}

	input.Rounding = &rounding

	return input
}

// WithoutDescription clears the stored description; it is sent as null
// (Midaz 4.7.0 and later). It cannot be combined with WithDescription.
func (input *UpdatePackageInput) WithoutDescription() *UpdatePackageInput {
	if input == nil {
		return nil
	}

	input.ClearDescription = true

	return input
}

// WithoutFeeRouteFrom clears the stored debit route of the fee under feeKey, sent as null, and keeps the fee,
// even beside a zero Fee. It needs every ledger pod on Midaz 4.9.0+: an older one refuses the whole update
// with 400 0053 and changes nothing. It cannot be combined with a set RouteFrom.
func (input *UpdatePackageInput) WithoutFeeRouteFrom(feeKey string) *UpdatePackageInput {
	if input == nil {
		return nil
	}

	input.ClearFeeRouteFrom = append(input.ClearFeeRouteFrom, feeKey)

	return input
}

// WithoutFeeRouteTo clears the stored credit route of the fee under feeKey, as WithoutFeeRouteFrom does the
// debit one.
func (input *UpdatePackageInput) WithoutFeeRouteTo(feeKey string) *UpdatePackageInput {
	if input == nil {
		return nil
	}

	input.ClearFeeRouteTo = append(input.ClearFeeRouteTo, feeKey)

	return input
}

func (input *UpdatePackageInput) hasChanges() bool {
	if input == nil {
		return false
	}

	return input.FeeGroupLabel != nil ||
		input.Description != nil ||
		input.SegmentID != nil ||
		input.TransactionRoute != nil ||
		input.MinAmount != nil ||
		input.MaxAmount != nil ||
		input.WaivedAccounts != nil ||
		input.Fee != nil ||
		input.Enable != nil ||
		input.Rounding != nil ||
		input.ClearDescription ||
		len(input.ClearFeeRouteFrom) > 0 ||
		len(input.ClearFeeRouteTo) > 0
}

// Validate rejects an empty PATCH, since an empty update payload is a no-op
// round trip, a description or a fee route both set and cleared, and, when set,
// checks the rounding scale and mode.
func (input *UpdatePackageInput) Validate() error {
	if input == nil {
		return errors.New("input cannot be nil")
	}

	if !input.hasChanges() {
		return errors.New("empty update payload not allowed")
	}

	var errs validation.FieldErrors

	input.appendClearConflicts(&errs)

	if input.Rounding != nil {
		validateFeeRounding(&errs, *input.Rounding)
	}

	return errs.OrNil()
}

// appendClearConflicts records a description or a fee route both set and
// cleared, which no single request can express.
func (input *UpdatePackageInput) appendClearConflicts(errs *validation.FieldErrors) {
	if input.ClearDescription && input.Description != nil {
		errs.Append("description", "cannot be set and cleared in the same request")
	}

	for _, key := range input.ClearFeeRouteFrom {
		if input.Fee[key].RouteFrom != nil {
			errs.Append("fees["+key+"].routeFrom", "cannot be set and cleared in the same request")
		}
	}

	for _, key := range input.ClearFeeRouteTo {
		if input.Fee[key].RouteTo != nil {
			errs.Append("fees["+key+"].routeTo", "cannot be set and cleared in the same request")
		}
	}
}

// MarshalJSON emits only the fields that were set, under their server wire
// names. A cleared description or fee route is emitted as null; one both set
// and cleared is refused with the same field error Validate returns.
func (input *UpdatePackageInput) MarshalJSON() ([]byte, error) {
	if input == nil {
		return []byte("null"), nil
	}

	var conflict validation.FieldErrors

	input.appendClearConflicts(&conflict)

	if err := conflict.OrNil(); err != nil {
		return nil, err
	}

	payload := map[string]any{}

	if input.FeeGroupLabel != nil {
		payload["feeGroupLabel"] = input.FeeGroupLabel
	}

	if input.Description != nil {
		payload["description"] = input.Description
	}

	if input.ClearDescription {
		payload["description"] = nil
	}

	if input.SegmentID != nil {
		payload["segmentId"] = input.SegmentID
	}

	if input.TransactionRoute != nil {
		payload["transactionRoute"] = input.TransactionRoute
	}

	if input.MinAmount != nil {
		payload["minimumAmount"] = input.MinAmount
	}

	if input.MaxAmount != nil {
		payload["maximumAmount"] = input.MaxAmount
	}

	if input.WaivedAccounts != nil {
		payload["waivedAccounts"] = input.WaivedAccounts
	}

	if err := input.addFees(payload); err != nil {
		return nil, err
	}

	if input.Enable != nil {
		payload["enable"] = input.Enable
	}

	if input.Rounding != nil {
		payload["rounding"] = input.Rounding
	}

	return json.Marshal(payload)
}

// addFees writes the fees to send into payload, with every cleared route as null.
func (input *UpdatePackageInput) addFees(payload map[string]any) error {
	fees := make(map[string]any, len(input.Fee))
	for key, fee := range input.Fee {
		fees[key] = fee
	}

	for _, key := range input.ClearFeeRouteFrom {
		if err := nestNullField(fees, key, "routeFrom"); err != nil {
			return err
		}
	}

	for _, key := range input.ClearFeeRouteTo {
		if err := nestNullField(fees, key, "routeTo"); err != nil {
			return err
		}
	}

	if input.Fee != nil || len(fees) > 0 {
		payload["fees"] = fees
	}

	return nil
}

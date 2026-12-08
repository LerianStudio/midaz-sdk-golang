package format_test

import (
	"errors"
	"testing"
	"time"

	"github.com/LerianStudio/midaz-sdk-golang/v6/models"
	"github.com/LerianStudio/midaz-sdk-golang/v6/pkg/format"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestFormatAmount(t *testing.T) {
	testCases := []struct {
		name     string
		amount   int64
		scale    int
		expected string
	}{
		{
			name:     "Positive integer",
			amount:   100,
			scale:    0,
			expected: "100",
		},
		{
			name:     "Positive decimal",
			amount:   12345,
			scale:    2,
			expected: "123.45",
		},
		{
			name:     "Negative decimal",
			amount:   -5075,
			scale:    2,
			expected: "-50.75",
		},
		{
			name:     "Zero amount",
			amount:   0,
			scale:    2,
			expected: "0.00",
		},
		{
			name:     "Small decimal",
			amount:   5,
			scale:    2,
			expected: "0.05",
		},
		{
			name:     "Very small decimal",
			amount:   1,
			scale:    5,
			expected: "0.00001",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			result := format.FormatAmount(tc.amount, tc.scale)
			assert.Equal(t, tc.expected, result)
		})
	}
}

func TestFormatTransaction(t *testing.T) {
	// Test nil transaction
	summary := format.FormatTransaction(nil)
	assert.Equal(t, "Invalid transaction: nil", summary)

	// Test minimal transaction
	tx := &models.Transaction{
		ID:        "tx-123",
		Amount:    "100",
		AssetCode: "USD",
		Status:    models.Status{Code: "APPROVED"},
	}
	summary = format.FormatTransaction(tx)
	assert.Equal(t, "Transaction: 100 USD (Approved)", summary)

	// Test deposit transaction
	depositTx := &models.Transaction{
		ID:        "tx-deposit",
		Amount:    "250",
		AssetCode: "USD",
		Status:    models.Status{Code: "APPROVED"},
		Operations: []models.Operation{
			{
				Type:         "CREDIT",
				AccountID:    "acc-ext",
				AccountAlias: "@external/USD",
			},
			{
				Type:         "DEBIT",
				AccountID:    "acc-target",
				AccountAlias: "customer-account",
			},
		},
	}
	summary = format.FormatTransaction(depositTx)
	assert.Equal(t, "Deposit: 250 USD from customer-account (Approved)", summary)

	// Test withdrawal transaction
	withdrawalTx := &models.Transaction{
		ID:        "tx-withdrawal",
		Amount:    "50",
		AssetCode: "USD",
		Status:    models.Status{Code: "PENDING"},
		Operations: []models.Operation{
			{
				Type:         "DEBIT",
				AccountID:    "acc-source",
				AccountAlias: "savings-account",
			},
			{
				Type:         "CREDIT",
				AccountID:    "acc-ext",
				AccountAlias: "@external/USD",
			},
		},
	}
	summary = format.FormatTransaction(withdrawalTx)
	assert.Equal(t, "Withdrawal: 50 USD from savings-account (Pending)", summary)

	// Test transfer transaction
	transferTx := &models.Transaction{
		ID:        "tx-transfer",
		Amount:    "15",
		AssetCode: "USD",
		Status:    models.Status{Code: "APPROVED"},
		Operations: []models.Operation{
			{
				Type:         "DEBIT",
				AccountID:    "acc-source",
				AccountAlias: "checking",
			},
			{
				Type:         "CREDIT",
				AccountID:    "acc-target",
				AccountAlias: "savings",
			},
		},
	}
	summary = format.FormatTransaction(transferTx)
	assert.Equal(t, "Transfer: 15 USD from checking to savings (Approved)", summary)

	// Test transaction with multiple sources/destinations
	multiTx := &models.Transaction{
		ID:        "tx-multi",
		Amount:    "20",
		AssetCode: "USD",
		Status:    models.Status{Code: "APPROVED"},
		Operations: []models.Operation{
			{
				Type:         "DEBIT",
				AccountID:    "acc-source1",
				AccountAlias: "checking1",
			},
			{
				Type:         "DEBIT",
				AccountID:    "acc-source2",
				AccountAlias: "checking2",
			},
			{
				Type:         "CREDIT",
				AccountID:    "acc-target1",
				AccountAlias: "savings1",
			},
			{
				Type:         "CREDIT",
				AccountID:    "acc-target2",
				AccountAlias: "savings2",
			},
		},
	}
	summary = format.FormatTransaction(multiTx)
	assert.Equal(t, "Transfer: 20 USD from multiple accounts (2) to multiple accounts (2) (Approved)", summary)
}

func TestFormatDate(t *testing.T) {
	now := time.Date(2023, 5, 15, 10, 30, 0, 0, time.UTC)

	formatted := format.FormatDate(now)
	assert.Equal(t, "2023-05-15", formatted)

	zeroTime := time.Time{}
	formatted = format.FormatDate(zeroTime)
	assert.Equal(t, "N/A", formatted)
}

func TestFormatDateTimeWithOptions(t *testing.T) {
	now := time.Date(2023, 5, 15, 10, 30, 45, 0, time.UTC)

	// Test with default options
	formatted, err := format.FormatDateTimeWithOptions(now)
	require.NoError(t, err)
	assert.Equal(t, "2023-05-15 10:30:45", formatted)

	// Test with custom format
	formatted, err = format.FormatDateTimeWithOptions(now, format.WithFormat("Monday, Jan 2 2006"))
	require.NoError(t, err)
	assert.Equal(t, "Monday, May 15 2023", formatted)

	// Test with default value
	zeroTime := time.Time{}
	formatted, err = format.FormatDateTimeWithOptions(zeroTime, format.WithDefaultValue("NOT AVAILABLE"))
	require.NoError(t, err)
	assert.Equal(t, "NOT AVAILABLE", formatted)

	// Test with no default on zero
	formatted, err = format.FormatDateTimeWithOptions(zeroTime, format.WithDefaultOnZero(false))
	require.NoError(t, err)
	assert.Equal(t, "0001-01-01 00:00:00", formatted)

	// Test with UTC conversion
	nonUTCLocation, err := time.LoadLocation("America/New_York")
	require.NoError(t, err)

	nonUTCTime := time.Date(2023, 5, 15, 10, 30, 45, 0, nonUTCLocation)
	formatted, err = format.FormatDateTimeWithOptions(nonUTCTime, format.WithUTC(true))
	require.NoError(t, err)

	// The UTC time should be different from the non-UTC time
	nonUTCFormatted := nonUTCTime.Format("2006-01-02 15:04:05")
	utcFormatted := nonUTCTime.UTC().Format("2006-01-02 15:04:05")
	assert.Equal(t, utcFormatted, formatted)
	assert.NotEqual(t, nonUTCFormatted, formatted)

	// Test with error
	_, err = format.FormatDateTimeWithOptions(now, func(_ *format.DateTimeOptions) error {
		return errors.New("test error")
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "test error")
}

func TestFormatTime(t *testing.T) {
	now := time.Date(2023, 5, 15, 10, 30, 45, 0, time.UTC)

	formatted := format.FormatTime(now)
	assert.Equal(t, "10:30:45", formatted)

	zeroTime := time.Time{}
	formatted = format.FormatTime(zeroTime)
	assert.Equal(t, "N/A", formatted)
}

func TestFormatDateTime(t *testing.T) {
	now := time.Date(2023, 5, 15, 10, 30, 45, 0, time.UTC)

	formatted := format.FormatDateTime(now)
	assert.Equal(t, "2023-05-15 10:30:45", formatted)

	zeroTime := time.Time{}
	formatted = format.FormatDateTime(zeroTime)
	assert.Equal(t, "N/A", formatted)
}

func TestFormatDuration(t *testing.T) {
	testCases := []struct {
		name     string
		duration time.Duration
		expected string
	}{
		{
			name:     "Microseconds",
			duration: 500 * time.Microsecond,
			expected: "500μs",
		},
		{
			name:     "Milliseconds",
			duration: 500 * time.Millisecond,
			expected: "500ms",
		},
		{
			name:     "Seconds",
			duration: 5 * time.Second,
			expected: "5.00s",
		},
		{
			name:     "Minutes and seconds",
			duration: 5*time.Minute + 30*time.Second,
			expected: "5m 30s",
		},
		{
			name:     "Hours and minutes",
			duration: 2*time.Hour + 45*time.Minute,
			expected: "2h 45m",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			result := format.FormatDuration(tc.duration)
			assert.Equal(t, tc.expected, result)
		})
	}
}

func TestFormatDurationWithOptions(t *testing.T) {
	duration := 2*time.Hour + 45*time.Minute + 30*time.Second

	// Test with default options
	result, err := format.FormatDurationWithOptions(duration)
	require.NoError(t, err)
	assert.Equal(t, "2h 45m", result)

	// Test with long units
	result, err = format.FormatDurationWithOptions(duration, format.WithShortUnits(false))
	require.NoError(t, err)
	assert.Equal(t, "2 hours 45 minutes", result)

	// Test with max components = 3
	result, err = format.FormatDurationWithOptions(duration, format.WithMaxComponents(3))
	require.NoError(t, err)
	assert.Equal(t, "2h 45m 30s", result)

	// Test with max components = 1
	result, err = format.FormatDurationWithOptions(duration, format.WithMaxComponents(1))
	require.NoError(t, err)
	assert.Equal(t, "2h", result)

	// Test with different precision for seconds
	result, err = format.FormatDurationWithOptions(5*time.Second+500*time.Millisecond, format.WithPrecision(3))
	require.NoError(t, err)
	assert.Equal(t, "5.500s", result)

	// Test with error
	_, err = format.FormatDurationWithOptions(duration, func(_ *format.DurationOptions) error {
		return errors.New("test error")
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "test error")
}

func TestFormatISODate(t *testing.T) {
	now := time.Date(2023, 5, 15, 10, 30, 0, 0, time.UTC)

	formatted := format.FormatISODate(now)
	assert.Equal(t, "2023-05-15", formatted)

	zeroTime := time.Time{}
	formatted = format.FormatISODate(zeroTime)
	assert.Equal(t, "N/A", formatted)
}

func TestFormatISODateTime(t *testing.T) {
	now := time.Date(2023, 5, 15, 10, 30, 45, 0, time.UTC)

	formatted := format.FormatISODateTime(now)
	assert.Equal(t, "2023-05-15T10:30:45Z", formatted)

	zeroTime := time.Time{}
	formatted = format.FormatISODateTime(zeroTime)
	assert.Equal(t, "N/A", formatted)
}

func TestFormatAmountWithOptions(t *testing.T) {
	// Test with default options
	result, err := format.FormatAmountWithOptions(12345, 2)
	require.NoError(t, err)
	assert.Equal(t, "123.45", result)

	// Test with thousands separator
	result, err = format.FormatAmountWithOptions(1234567, 2,
		format.WithThousandsSeparator(","))
	require.NoError(t, err)
	assert.Equal(t, "12,345.67", result)

	// Test with custom decimal separator
	result, err = format.FormatAmountWithOptions(12345, 2,
		format.WithDecimalSeparator(","))
	require.NoError(t, err)
	assert.Equal(t, "123,45", result)

	// Test with both separators
	result, err = format.FormatAmountWithOptions(1234567, 2,
		format.WithThousandsSeparator("."),
		format.WithDecimalSeparator(","))
	require.NoError(t, err)
	assert.Equal(t, "12.345,67", result)

	// Test without scale
	result, err = format.FormatAmountWithOptions(12345, 0)
	require.NoError(t, err)
	assert.Equal(t, "12345", result)

	// Test with negative amount
	result, err = format.FormatAmountWithOptions(-12345, 2)
	require.NoError(t, err)
	assert.Equal(t, "-123.45", result)

	// Test with error
	_, err = format.FormatAmountWithOptions(12345, 2,
		func(_ *format.AmountOptions) error {
			return errors.New("test error")
		})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "test error")

	// Test with invalid decimal separator
	_, err = format.FormatAmountWithOptions(12345, 2,
		format.WithDecimalSeparator(""))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "decimal separator cannot be empty")
}

func TestFormatTransactionWithOptions(t *testing.T) {
	tx := &models.Transaction{
		ID:        "tx-123",
		Amount:    "100",
		AssetCode: "USD",
		Status:    models.Status{Code: "APPROVED"},
		CreatedAt: time.Date(2023, 5, 15, 10, 30, 45, 0, time.UTC),
		Operations: []models.Operation{
			{
				Type:         "DEBIT",
				AccountID:    "acc-source",
				AccountAlias: "checking",
			},
			{
				Type:         "CREDIT",
				AccountID:    "acc-target",
				AccountAlias: "savings",
			},
		},
	}

	// Test with default options
	result, err := format.FormatTransactionWithOptions(tx)
	require.NoError(t, err)
	assert.Equal(t, "Transfer: 100 USD from checking to savings (Approved)", result)

	// Test with include ID
	result, err = format.FormatTransactionWithOptions(tx, format.WithTransactionID(true))
	require.NoError(t, err)
	assert.Equal(t, "tx-123 - Transfer: 100 USD from checking to savings (Approved)", result)

	// Test with include timestamp
	result, err = format.FormatTransactionWithOptions(tx, format.WithTransactionTimestamp(true))
	require.NoError(t, err)
	assert.Equal(t, "2023-05-15 10:30:45 - Transfer: 100 USD from checking to savings (Approved)", result)

	// Test with custom status mapping
	result, err = format.FormatTransactionWithOptions(tx,
		format.WithCustomStatusMapping(map[string]string{
			"APPROVED": "Success",
			"PENDING":  "In Progress",
		}))
	require.NoError(t, err)
	assert.Equal(t, "Transfer: 100 USD from checking to savings (Success)", result)

	// Test with error
	_, err = format.FormatTransactionWithOptions(tx,
		func(_ *format.TransactionOptions) error {
			return errors.New("test error")
		})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "test error")

	// Test nil transaction
	result, err = format.FormatTransactionWithOptions(nil)
	require.NoError(t, err)
	assert.Equal(t, "Invalid transaction: nil", result)
}

func TestFormatTransactionWithExternalAliases(t *testing.T) {
	deposit := &models.Transaction{
		Amount:    "50.00",
		AssetCode: "BRL",
		Status:    models.Status{Code: "APPROVED"},
		Operations: []models.Operation{
			{Type: "DEBIT", AccountAlias: "@pi_12345678"},
			{Type: "CREDIT", AccountAlias: "wallet"},
		},
	}

	// Without the option, an own-alias external account reads as internal.
	result, err := format.TransactionWithOptions(deposit)
	require.NoError(t, err)
	assert.Equal(t, "Transfer: 50.00 BRL from @pi_12345678 to wallet (Approved)", result)

	result, err = format.TransactionWithOptions(deposit, format.WithExternalAliases("@pi_12345678"))
	require.NoError(t, err)
	assert.Equal(t, "Deposit: 50.00 BRL to wallet (Approved)", result)

	withdrawal := &models.Transaction{
		Amount:    "50.00",
		AssetCode: "BRL",
		Status:    models.Status{Code: "APPROVED"},
		Operations: []models.Operation{
			{Type: "DEBIT", AccountAlias: "wallet"},
			{Type: "CREDIT", AccountAlias: "@pi_12345678"},
		},
	}

	result, err = format.TransactionWithOptions(withdrawal, format.WithExternalAliases("@pi_12345678"))
	require.NoError(t, err)
	assert.Equal(t, "Withdrawal: 50.00 BRL from wallet (Approved)", result)

	// The "@external/" prefix still counts with the option set.
	prefixed := &models.Transaction{
		Amount:    "50.00",
		AssetCode: "BRL",
		Status:    models.Status{Code: "APPROVED"},
		Operations: []models.Operation{
			{Type: "DEBIT", AccountAlias: "@external/BRL"},
			{Type: "CREDIT", AccountAlias: "wallet"},
		},
	}

	result, err = format.TransactionWithOptions(prefixed, format.WithExternalAliases("@pi_12345678"))
	require.NoError(t, err)
	assert.Equal(t, "Deposit: 50.00 BRL to wallet (Approved)", result)
}

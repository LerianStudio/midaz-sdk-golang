package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/LerianStudio/midaz-sdk-golang/v6"
	"github.com/LerianStudio/midaz-sdk-golang/v6/models"
	"github.com/LerianStudio/midaz-sdk-golang/v6/pkg/data"
	gen "github.com/LerianStudio/midaz-sdk-golang/v6/pkg/generator"
	"github.com/LerianStudio/midaz-sdk-golang/v6/pkg/integrity"
	"github.com/LerianStudio/midaz-sdk-golang/v6/pkg/observability"
	txpkg "github.com/LerianStudio/midaz-sdk-golang/v6/pkg/transaction"
	"github.com/joho/godotenv"
)

type workflowState struct {
	demoConfig       demoConfig
	genConfig        gen.GeneratorConfig
	stepTimings      map[string]string
	apiCalls         int
	reportEntities   txpkg.ReportEntities
	accountTxnCounts map[string]int
}

type ledgerContext struct {
	org               *models.Organization
	ledger            *models.Ledger
	assetScales       map[string]int
	baseAccounts      []*models.Account
	hierarchyAccounts []*models.Account
	routes            demoRouteContext
}

type demoRouteContext struct {
	transactionRouteID string
	sourceRouteID      string
	destinationRouteID string
}

type cliFlags struct {
	timeoutSec        *int
	orgs              *int
	ledgersPerOrg     *int
	accountsPerLedger *int
	txPerAccount      *int
	concurrency       *int
	batchSize         *int
	orgLocale         *string
}

func newWorkflowState(cfg demoConfig, genCfg gen.GeneratorConfig) *workflowState {
	return &workflowState{
		demoConfig:       cfg,
		genConfig:        genCfg,
		stepTimings:      make(map[string]string),
		reportEntities:   txpkg.ReportEntities{Counts: txpkg.ReportEntityCounts{}},
		accountTxnCounts: make(map[string]int),
	}
}

func main() {
	flags := parseCLIFlags()
	flag.Parse()

	if err := run(flags, explicitCLIFlags()); err != nil {
		log.Printf("mass demo generator failed: %v", err)
		os.Exit(1)
	}
}

func run(flags cliFlags, explicit map[string]bool) error {
	userConfig, obsProvider, err := prepareRun(flags, explicit)
	if err != nil {
		return fmt.Errorf("failed to prepare run: %w", err)
	}
	defer shutdownObservability(obsProvider)

	ctx, c, gcfg, shutdownFn, err := setupSDKAndContext(userConfig, obsProvider)
	if err != nil {
		return fmt.Errorf("failed to setup SDK and context: %w", err)
	}
	defer shutdownFn()

	orgTemplates, assetTemplates, accountTemplates, err := loadTemplates()
	if err != nil {
		return fmt.Errorf("failed to load templates: %w", err)
	}

	if userConfig.doDemoVal {
		if err := runGenerationWorkflow(ctx, c, obsProvider, gcfg, userConfig, orgTemplates, assetTemplates, accountTemplates); err != nil {
			return fmt.Errorf("failed to run generation workflow: %w", err)
		}
	}

	return nil
}

func parseCLIFlags() cliFlags {
	fileDefaults := getDemoFileDefaults()

	timeoutDefault := coalesceIntPtr(fileDefaults.Timeout, 120)
	orgsDefault := coalesceIntPtr(fileDefaults.Orgs, 2)
	ledgersDefault := coalesceIntPtr(fileDefaults.LedgersPerOrg, 2)
	accountsDefault := coalesceIntPtr(fileDefaults.AccountsPerLedger, 50)
	txDefault := coalesceIntPtr(fileDefaults.TxPerAccount, 20)
	concurrencyDefault := coalesceIntPtr(fileDefaults.Concurrency, 0)
	batchDefault := coalesceIntPtr(fileDefaults.BatchSize, 50)
	localeDefault := coalesceStringPtr(fileDefaults.Locale, "us")

	flags := cliFlags{
		timeoutSec:        flag.Int("timeout", timeoutDefault, "overall generation timeout in seconds"),
		orgs:              flag.Int("orgs", orgsDefault, "number of organizations to create"),
		ledgersPerOrg:     flag.Int("ledgers", ledgersDefault, "number of ledgers per organization"),
		accountsPerLedger: flag.Int("accounts", accountsDefault, "number of accounts per ledger"),
		txPerAccount:      flag.Int("tx", txDefault, "number of transactions per account (demo batch)"),
		concurrency:       flag.Int("concurrency", concurrencyDefault, "worker pool size (0 = auto)"),
		batchSize:         flag.Int("batch", batchDefault, "batch size for parallel ops"),
		orgLocale:         flag.String("org-locale", localeDefault, "organization locale (us|br)"),
	}

	return flags
}

func explicitCLIFlags() map[string]bool {
	seen := map[string]bool{}
	flag.Visit(func(f *flag.Flag) {
		seen[f.Name] = true
	})

	return seen
}

func formatAmountByScale(amount int64, scale int64) string {
	if scale == 0 {
		return strconv.FormatInt(amount, 10)
	}

	negative := amount < 0
	if negative {
		amount = -amount
	}

	pow := pow10(int(scale))
	whole := amount / pow
	frac := amount % pow
	fracStr := fmt.Sprintf("%0*d", int(scale), frac)

	if negative {
		return fmt.Sprintf("-%d.%s", whole, fracStr)
	}

	return fmt.Sprintf("%d.%s", whole, fracStr)
}

func pow10(scale int) int64 {
	if scale < 0 {
		return 1
	}
	if scale > 18 {
		// Clamp to max safe scale for int64
		scale = 18
	}
	result := int64(1)
	for i := 0; i < scale; i++ {
		result *= 10
	}
	return result
}

func askString(r *bufio.Reader, prompt, def string) string {
	fmt.Printf("%s [%s]: ", prompt, def)

	line, err := r.ReadString('\n')
	if err != nil {
		log.Printf("warning: failed to read input: %v", err)
		return def
	}

	line = strings.TrimSpace(line)

	if line == "" {
		return def
	}

	return line
}

func askInt(r *bufio.Reader, prompt string, def int) int {
	for {
		fmt.Printf("%s [%d]: ", prompt, def)

		line, err := r.ReadString('\n')
		if err != nil {
			log.Printf("warning: failed to read input: %v", err)
			return def
		}

		line = strings.TrimSpace(line)

		if line == "" {
			return def
		}

		n, err := strconv.Atoi(line)
		if err == nil {
			return n
		}

		fmt.Println("Please enter a valid integer.")
	}
}

func askBool(r *bufio.Reader, prompt string, def bool) bool {
	for {
		label := "[y/N]"
		if def {
			label = "[Y/n]"
		}

		fmt.Printf("%s %s: ", prompt, label)

		line, err := r.ReadString('\n')
		if err != nil {
			log.Printf("warning: failed to read input: %v", err)
			return def
		}

		line = strings.TrimSpace(strings.ToLower(line))

		if line == "" {
			return def
		}

		if line == "y" || line == "yes" {
			return true
		}

		if line == "n" || line == "no" {
			return false
		}

		fmt.Println("Please answer y or n.")
	}
}

func prepareRun(flags cliFlags, explicit map[string]bool) (demoConfig, observability.Provider, error) {
	if err := godotenv.Load("examples/mass-demo-generator/.env"); err != nil {
		log.Printf("note: could not load examples/mass-demo-generator/.env: %v", err)
	}

	if err := godotenv.Load(); err != nil {
		log.Printf("note: could not load .env: %v", err)
	}

	obsProvider, err := observability.New(context.Background(),
		observability.WithServiceName("mass-demo-generator"),
		observability.WithServiceVersion("0.1.0"),
		observability.WithEnvironment("local"),
		observability.WithComponentEnabled(true, true, true),
	)
	if err != nil {
		return demoConfig{}, nil, fmt.Errorf("failed to create observability provider: %w", err)
	}

	userConfig := gatherUserConfiguration(
		flags.timeoutSec,
		flags.orgs,
		flags.ledgersPerOrg,
		flags.accountsPerLedger,
		flags.txPerAccount,
		flags.concurrency,
		flags.batchSize,
		flags.orgLocale,
		explicit,
	)
	if err := validateDemoConfig(userConfig); err != nil {
		if shutdownErr := obsProvider.Shutdown(context.Background()); shutdownErr != nil {
			log.Printf("warning: observability shutdown after invalid config failed: %v", shutdownErr)
		}

		return demoConfig{}, nil, err
	}

	return userConfig, obsProvider, nil
}

func shutdownObservability(obsProvider observability.Provider) {
	if obsProvider == nil {
		return
	}

	sdCtx, sdCancel := context.WithTimeout(context.Background(), 1*time.Second)
	defer sdCancel()

	if err := obsProvider.Shutdown(sdCtx); err != nil {
		log.Printf("warning: observability shutdown failed: %v", err)
	}
}

func loadTemplates() ([]data.OrgTemplate, []data.AssetTemplate, []data.AccountTemplate, error) {
	orgTemplates := data.DefaultOrganizations()
	if len(orgTemplates) == 0 {
		return nil, nil, nil, errors.New("no organization templates available")
	}

	assetTemplates := data.AllAssetTemplates()
	if len(assetTemplates) == 0 {
		return nil, nil, nil, errors.New("no asset templates available")
	}

	accountTemplates := data.AllAccountTemplates()
	if len(accountTemplates) == 0 {
		return nil, nil, nil, errors.New("no account templates available")
	}

	for _, ot := range orgTemplates {
		if err := data.ValidateOrgTemplate(ot); err != nil {
			return nil, nil, nil, fmt.Errorf("org template invalid: %w", err)
		}
	}

	for _, at := range assetTemplates {
		if err := data.ValidateAssetTemplate(at); err != nil {
			return nil, nil, nil, fmt.Errorf("asset template invalid (%s): %w", at.Code, err)
		}
	}

	for _, acct := range accountTemplates {
		if err := data.ValidateAccountTemplate(acct); err != nil {
			return nil, nil, nil, fmt.Errorf("account template invalid (%s): %w", acct.Name, err)
		}
	}

	fmt.Printf("Templates loaded: orgs=%d assets=%d accounts=%d\n", len(orgTemplates), len(assetTemplates), len(accountTemplates))
	fmt.Println("Templates validated: data constraints look good.")

	return orgTemplates, assetTemplates, accountTemplates, nil
}

//nolint:gocognit,gocyclo,cyclop,revive,funlen // Demo workflow function - complexity acceptable for example code showing complete flow
func runGenerationWorkflow(ctx context.Context, c *midaz.Client, obsProvider observability.Provider, gcfg gen.GeneratorConfig, userConfig demoConfig, orgTemplates []data.OrgTemplate, assetTemplates []data.AssetTemplate, accountTemplates []data.AccountTemplate) error {
	fmt.Println("\n🚀 Running generation workflow (org + ledger + assets + accounts + transactions)...")

	state := newWorkflowState(userConfig, gcfg)

	orgGen := gen.NewOrganizationGenerator(c.Entity, obsProvider)
	ledGen := gen.NewLedgerGenerator(c.Entity, obsProvider, "")
	assetGen := gen.NewAssetGenerator(c.Entity, obsProvider)

	ledgerContexts := make([]*ledgerContext, 0, userConfig.orgsVal*userConfig.ledgersPerOrgVal)

	for orgIdx := 0; orgIdx < userConfig.orgsVal; orgIdx++ {
		template := orgTemplates[orgIdx%len(orgTemplates)]
		org, ledgers, err := createOrganizationResources(ctx, orgGen, ledGen, assetGen, state, template, assetTemplates, orgIdx, userConfig.ledgersPerOrgVal)
		if err != nil {
			return fmt.Errorf("failed to create organization resources: %w", err)
		}

		for _, lc := range ledgers {
			accounts, portfolio, segNA, segEU, routes, err := createAccountResources(ctx, c, obsProvider, state, org, lc.ledger, accountTemplates)
			if err != nil {
				return fmt.Errorf("failed to create account resources: %w", err)
			}
			lc.baseAccounts = accounts
			lc.routes = routes

			if state.demoConfig.createHierarchyVal {
				hierarchyAccounts, err := createAccountHierarchy(ctx, c, obsProvider, state, org, lc.ledger, portfolio, segNA, segEU)
				if err != nil {
					return fmt.Errorf("failed to create account hierarchy: %w", err)
				}
				lc.hierarchyAccounts = hierarchyAccounts
			}

			ledgerContexts = append(ledgerContexts, lc)
		}
	}

	allResults := make([]txpkg.BatchResult, 0)
	allAccounts := make([]*models.Account, 0)
	var reportOrg *models.Organization
	var reportLedger *models.Ledger

	if state.demoConfig.runBatchVal {
		for _, lc := range ledgerContexts {
			results, err := runAccountTransactions(ctx, c, state, lc.org, lc.ledger, lc.assetScales, lc.baseAccounts, lc.routes)
			if err != nil {
				return err
			}

			allResults = append(allResults, results...)
			allAccounts = append(allAccounts, lc.baseAccounts...)
			if reportOrg == nil {
				reportOrg = lc.org
				reportLedger = lc.ledger
			}
		}
	}

	// The V2-only phase runs AFTER the /v1 batch and BEFORE the report, so the
	// entities it creates reach the artifacts. It never touches
	// state.accountTxnCounts: that map is what the /v1 volume assertion below
	// counts, and a /v2 transaction is not part of that target.
	if state.demoConfig.runV2Val {
		for _, lc := range ledgerContexts {
			if err := runV2Phases(ctx, c, state, lc); err != nil {
				return err
			}
		}

		// Metadata indexes are a GLOBAL resource (/v2/settings/...), so the
		// cycle runs once for the whole run rather than once per ledger.
		runV2MetadataIndexPhase(ctx, c, state)
	}

	// The report is written when EITHER phase ran. It used to be written only
	// after the /v1 batch, so a DEMO_RUN_BATCH=false + DEMO_RUN_V2=true run
	// created holders, accounts, instruments, fee and billing packages and V2
	// transactions on a live stack and then produced no artifact naming any of
	// them. The batch-specific parts stay gated on the batch: no results means no
	// batch summary to print.
	if state.demoConfig.runBatchVal || state.demoConfig.runV2Val {
		// On a V2-only run nothing above picked the org/ledger the report is
		// headed with, because that used to happen inside the batch loop.
		if reportOrg == nil && len(ledgerContexts) > 0 {
			reportOrg = ledgerContexts[0].org
			reportLedger = ledgerContexts[0].ledger
		}

		if reportOrg != nil && reportLedger != nil {
			generateFinalReport(ctx, c, state, reportOrg, reportLedger, allResults, allAccounts)
		}
	}

	configuredTarget := 0
	if state.demoConfig.runBatchVal {
		configuredTarget = state.demoConfig.orgsVal * state.demoConfig.ledgersPerOrgVal * state.demoConfig.accountsPerLedgerVal * state.demoConfig.txPerAccountVal
	}
	generated := 0
	for _, count := range state.accountTxnCounts {
		generated += count
	}

	fmt.Printf("Configured transaction target: %d\n", configuredTarget)
	fmt.Printf("Transactions generated: %d across %d accounts\n", generated, len(state.accountTxnCounts))
	if state.demoConfig.runBatchVal && generated != configuredTarget {
		return fmt.Errorf("generated transaction count %d did not match configured target %d", generated, configuredTarget)
	} else if state.demoConfig.runBatchVal {
		fmt.Println("✅ Generated transaction volume matches configured target.")
	}

	if err := saveEntitiesIDs("./mass-demo-entities.json", state.reportEntities.IDs); err != nil {
		return fmt.Errorf("failed to save entity IDs: %w", err)
	}

	fmt.Println("✅ Generation run complete.")
	return nil
}

func createOrganizationResources(ctx context.Context, orgGen gen.OrganizationGenerator, ledGen gen.LedgerGenerator, assetGen gen.AssetGenerator, state *workflowState, tpl data.OrgTemplate, assetTemplates []data.AssetTemplate, orgIdx int, ledgersPerOrg int) (*models.Organization, []*ledgerContext, error) {
	t0 := time.Now()

	orgTemplate := tpl
	orgTemplate.LegalName = fmt.Sprintf("%s %d", tpl.LegalName, orgIdx+1)
	applyOrganizationLocale(&orgTemplate, state.demoConfig.orgLocaleVal, orgIdx)

	org, err := orgGen.Generate(ctx, orgTemplate)
	if err != nil {
		return nil, nil, fmt.Errorf("organization generation failed: %w", err)
	}

	state.apiCalls++
	state.reportEntities.Counts.Organizations++
	state.reportEntities.IDs.OrganizationIDs = append(state.reportEntities.IDs.OrganizationIDs, org.ID)
	fmt.Println("Created org:", shortID(org.ID), org.LegalName)

	ledgerContexts := make([]*ledgerContext, 0, ledgersPerOrg)

	for ledgerIdx := 0; ledgerIdx < ledgersPerOrg; ledgerIdx++ {
		ledgerTemplate := data.LedgerTemplate{
			Name:     fmt.Sprintf("Demo Ledger %d-%d", orgIdx+1, ledgerIdx+1),
			Status:   models.NewStatus(models.StatusActive),
			Metadata: map[string]any{"purpose": "operational", "demo_index": ledgerIdx + 1},
		}

		ledger, err := ledGen.Generate(ctx, org.ID, ledgerTemplate)
		if err != nil {
			return nil, nil, fmt.Errorf("ledger generation failed: %w", err)
		}

		state.apiCalls++
		state.reportEntities.Counts.Ledgers++
		state.reportEntities.IDs.LedgerIDs = append(state.reportEntities.IDs.LedgerIDs, ledger.ID)
		fmt.Println("Created ledger:", shortID(ledger.ID), ledger.Name)

		assetCtx := gen.WithOrgID(ctx, org.ID)
		assetScales := map[string]int{}
		assetLimit := state.demoConfig.assetsCountVal
		if assetLimit <= 0 {
			assetLimit = 1
		}

		for i := 0; i < assetLimit; i++ {
			tpl := assetTemplates[i%len(assetTemplates)]

			asset, err := assetGen.Generate(assetCtx, ledger.ID, tpl)
			if err != nil {
				return nil, nil, fmt.Errorf("asset generation failed for %s: %w", tpl.Code, err)
			}

			state.apiCalls++
			state.reportEntities.Counts.Assets++
			state.reportEntities.IDs.AssetIDs = append(state.reportEntities.IDs.AssetIDs, asset.ID)
			assetScales[asset.Code] = tpl.Scale

			fmt.Println("Created asset:", shortID(asset.ID), asset.Code)
		}

		ledgerContexts = append(ledgerContexts, &ledgerContext{org: org, ledger: ledger, assetScales: assetScales})
	}

	state.stepTimings[fmt.Sprintf("org_%d_setup", orgIdx+1)] = time.Since(t0).String()

	return org, ledgerContexts, nil
}

func applyOrganizationLocale(template *data.OrgTemplate, locale string, _ int) {
	if template == nil || locale != "br" {
		return
	}

	template.Address = models.NewAddress("Avenida Paulista 1000", "01310-100", "Sao Paulo", "SP", "BR")
	if template.Metadata == nil {
		template.Metadata = map[string]any{}
	}
	template.Metadata["locale"] = "br"
}

//nolint:funlen // Demo function - length acceptable for example code showing complete resource creation
func createAccountResources(ctx context.Context, c *midaz.Client, obsProvider observability.Provider, state *workflowState, org *models.Organization, ledger *models.Ledger, accountTemplates []data.AccountTemplate) (accounts []*models.Account, portfolio *models.Portfolio, segNA *models.Segment, segEU *models.Segment, routes demoRouteContext, err error) {
	atGen := gen.NewAccountTypeGenerator(c.Entity, obsProvider)
	if _, err := atGen.GenerateDefaults(ctx, org.ID, ledger.ID); err != nil {
		return nil, nil, nil, nil, demoRouteContext{}, fmt.Errorf("account type generation failed: %w", err)
	}

	state.apiCalls++
	fmt.Println("Created default account types")

	orGen := gen.NewOperationRouteGenerator(c.Entity, obsProvider)
	opRoutes, err := orGen.GenerateDefaults(ctx, org.ID, ledger.ID)
	if err != nil {
		return nil, nil, nil, nil, demoRouteContext{}, fmt.Errorf("operation routes generation failed: %w", err)
	}

	state.apiCalls += len(opRoutes)
	fmt.Printf("Created operation routes: %d\n", len(opRoutes))

	trGen := gen.NewTransactionRouteGenerator(c.Entity, obsProvider)
	troutes, err := trGen.GenerateDefaults(ctx, org.ID, ledger.ID, opRoutes)
	if err != nil {
		return nil, nil, nil, nil, demoRouteContext{}, fmt.Errorf("transaction routes generation failed: %w", err)
	}

	state.apiCalls += len(troutes)
	fmt.Printf("Created transaction routes: %d\n", len(troutes))
	routes, err = selectDemoRoutes(opRoutes, troutes)
	if err != nil {
		return nil, nil, nil, nil, demoRouteContext{}, fmt.Errorf("demo route selection failed: %w", err)
	}

	accGen := gen.NewAccountGenerator(c.Entity, obsProvider)
	totalAccounts := state.demoConfig.accountsPerLedgerVal
	if totalAccounts <= 0 {
		totalAccounts = 1
	}

	batch := make([]data.AccountTemplate, 0, totalAccounts)
	prefix := shortID(ledger.ID)

	for i := 0; i < totalAccounts; i++ {
		base := accountTemplates[i%len(accountTemplates)]
		clone := cloneAccountTemplate(base)
		alias := fmt.Sprintf("%s_acct_%03d", prefix, i+1)
		clone.Alias = &alias
		if clone.Metadata == nil {
			clone.Metadata = map[string]any{}
		}
		clone.Metadata["demo_account_index"] = i + 1
		batch = append(batch, clone)
	}

	tAcc := time.Now()
	created, err := accGen.GenerateBatch(ctx, org.ID, ledger.ID, state.demoConfig.assetCodeVal, batch)
	if err != nil {
		return nil, nil, nil, nil, demoRouteContext{}, fmt.Errorf("account generation failed: %w", err)
	}

	state.apiCalls += len(created)
	state.reportEntities.Counts.Accounts += len(created)
	for _, account := range created {
		state.reportEntities.IDs.AccountIDs = append(state.reportEntities.IDs.AccountIDs, account.ID)
	}

	state.stepTimings[fmt.Sprintf("ledger_%s_accounts", ledger.ID)] = time.Since(tAcc).String()
	fmt.Println("Created accounts:", len(created))

	pGen := gen.NewPortfolioGenerator(c.Entity, obsProvider)
	tPS := time.Now()
	portfolioName := fmt.Sprintf("Customer Portfolio %s", prefix)
	portfolio, err = pGen.Generate(ctx, org.ID, ledger.ID, portfolioName, fmt.Sprintf("demo-entity-%s", prefix), map[string]any{"category": "customer"})
	if err != nil {
		return nil, nil, nil, nil, demoRouteContext{}, fmt.Errorf("portfolio generation failed: %w", err)
	}

	state.apiCalls++
	state.reportEntities.Counts.Portfolios++
	state.reportEntities.IDs.PortfolioIDs = append(state.reportEntities.IDs.PortfolioIDs, portfolio.ID)
	fmt.Println("Created portfolio:", shortID(portfolio.ID))

	sGen := gen.NewSegmentGenerator(c.Entity, obsProvider)
	segNA, err = sGen.Generate(ctx, org.ID, ledger.ID, fmt.Sprintf("NA-%s", prefix), map[string]any{"region": "north_america", "ledger": ledger.ID})
	if err != nil {
		return nil, nil, nil, nil, demoRouteContext{}, fmt.Errorf("segment generation failed: %w", err)
	}

	state.apiCalls++
	segEU, err = sGen.Generate(ctx, org.ID, ledger.ID, fmt.Sprintf("EU-%s", prefix), map[string]any{"region": "europe", "ledger": ledger.ID})
	if err != nil {
		return nil, nil, nil, nil, demoRouteContext{}, fmt.Errorf("segment generation failed: %w", err)
	}

	state.apiCalls++
	state.reportEntities.Counts.Segments += 2
	state.reportEntities.IDs.SegmentIDs = append(state.reportEntities.IDs.SegmentIDs, segNA.ID, segEU.ID)
	state.stepTimings[fmt.Sprintf("ledger_%s_portfolio_segments", ledger.ID)] = time.Since(tPS).String()
	fmt.Println("Created segments:", shortID(segNA.ID), shortID(segEU.ID))

	return created, portfolio, segNA, segEU, routes, nil
}

func selectDemoRoutes(opRoutes []*models.OperationRoute, txRoutes []*models.TransactionRoute) (demoRouteContext, error) {
	routes := demoRouteContext{}
	for _, route := range opRoutes {
		if route == nil {
			continue
		}
		switch route.Title {
		case "Source: External (any)":
			routes.sourceRouteID = route.ID.String()
		case "Destination: Customer (CHECKING)":
			routes.destinationRouteID = route.ID.String()
		}
	}

	for _, route := range txRoutes {
		if route == nil {
			continue
		}
		if route.Title == "External Funding Flow" {
			routes.transactionRouteID = route.ID.String()
			break
		}
	}

	missing := make([]string, 0, 3)
	if routes.sourceRouteID == "" {
		missing = append(missing, "operation route Source: External (any)")
	}
	if routes.destinationRouteID == "" {
		missing = append(missing, "operation route Destination: Customer (CHECKING)")
	}
	if routes.transactionRouteID == "" {
		missing = append(missing, "transaction route External Funding Flow")
	}
	if len(missing) > 0 {
		return demoRouteContext{}, fmt.Errorf("missing required demo routes: %s", strings.Join(missing, ", "))
	}

	return routes, nil
}

func cloneAccountTemplate(base data.AccountTemplate) data.AccountTemplate {
	clone := base
	if base.Metadata != nil {
		meta := make(map[string]any, len(base.Metadata))
		for k, v := range base.Metadata {
			meta[k] = v
		}
		clone.Metadata = meta
	}
	clone.Alias = nil
	return clone
}

func createAccountHierarchy(ctx context.Context, c *midaz.Client, obsProvider observability.Provider, state *workflowState, org *models.Organization, ledger *models.Ledger, portfolio *models.Portfolio, segNA *models.Segment, segEU *models.Segment) ([]*models.Account, error) {
	accGen := gen.NewAccountGenerator(c.Entity, obsProvider)
	hGen := gen.NewAccountHierarchyGenerator(accGen)

	prefix := shortID(ledger.ID)
	customersRootAlias := fmt.Sprintf("customers_root_%s", prefix)
	customerAAlias := fmt.Sprintf("customer_a_%s", prefix)
	customerBAlias := fmt.Sprintf("customer_b_%s", prefix)

	nodes := []gen.AccountNode{
		{
			Template: data.AccountTemplate{
				Name:           "Customers Root",
				Type:           "deposit",
				Status:         models.NewStatus(models.StatusActive),
				Alias:          &customersRootAlias,
				AccountTypeKey: data.StrPtr("CHECKING"),
				PortfolioID:    &portfolio.ID,
				SegmentID:      &segNA.ID,
				Metadata:       map[string]any{"role": "internal", "group": "customers"},
			},
			Children: []gen.AccountNode{
				{Template: data.AccountTemplate{Name: "Customer A", Type: "deposit", Status: models.NewStatus(models.StatusActive), Alias: &customerAAlias, AccountTypeKey: data.StrPtr("CHECKING"), PortfolioID: &portfolio.ID, SegmentID: &segNA.ID, Metadata: map[string]any{"role": "customer"}}},
				{Template: data.AccountTemplate{Name: "Customer B", Type: "deposit", Status: models.NewStatus(models.StatusActive), Alias: &customerBAlias, AccountTypeKey: data.StrPtr("CHECKING"), PortfolioID: &portfolio.ID, SegmentID: &segEU.ID, Metadata: map[string]any{"role": "customer"}}},
			},
		},
	}

	tHier := time.Now()
	createdTree, err := hGen.GenerateTree(ctx, org.ID, ledger.ID, state.demoConfig.assetCodeVal, nodes)
	if err != nil {
		return nil, fmt.Errorf("account hierarchy generation failed: %w", err)
	}

	fmt.Println("Created account hierarchy nodes:", len(createdTree))

	state.apiCalls += len(createdTree)
	state.reportEntities.Counts.Accounts += len(createdTree)
	for _, account := range createdTree {
		state.reportEntities.IDs.AccountIDs = append(state.reportEntities.IDs.AccountIDs, account.ID)
	}

	state.stepTimings[fmt.Sprintf("ledger_%s_hierarchy", ledger.ID)] = time.Since(tHier).String()

	return createdTree, nil
}

func runAccountTransactions(ctx context.Context, c *midaz.Client, state *workflowState, org *models.Organization, ledger *models.Ledger, assetScales map[string]int, accounts []*models.Account, routes demoRouteContext) ([]txpkg.BatchResult, error) {
	if len(accounts) == 0 {
		fmt.Println("No accounts available for transaction demo; skipping batch run")
		return nil, nil
	}

	return processAccountTransactions(ctx, c, state, org, ledger, assetScales, accounts, routes)
}

func processAccountTransactions(ctx context.Context, c *midaz.Client, state *workflowState, org *models.Organization, ledger *models.Ledger, assetScales map[string]int, accounts []*models.Account, routes demoRouteContext) ([]txpkg.BatchResult, error) {
	scale := assetScales[state.demoConfig.assetCodeVal]
	if scale == 0 {
		scale = 2
	}

	amtGen := data.NewAmountGenerator(state.genConfig.GenerationSeed)
	inputs := buildAccountTransactions(state, accounts, scale, amtGen, routes)

	if len(inputs) == 0 {
		fmt.Println("No transaction inputs generated; skipping batch run")
		return nil, nil
	}

	if state.demoConfig.txPerAccountVal > 0 {
		first := inputs[0]
		fmt.Printf("Previewing first transaction for ledger %s: asset=%s amount=%v sources=%d destinations=%d\n",
			ledger.ID,
			first.Send.Asset,
			first.Send.Value,
			len(first.Send.Source.From),
			len(first.Send.Distribute.To),
		)
	}

	options := txpkg.DefaultBatchOptions()
	options.RetryCount = 0 // SDK HTTP retries already protect unsafe calls with caller idempotency keys.
	if state.genConfig.ConcurrencyLevel > 0 {
		options.Concurrency = state.genConfig.ConcurrencyLevel
	}
	if state.genConfig.BatchSize > 0 {
		options.BatchSize = state.genConfig.BatchSize
	}

	batchCtx, batchCancel := context.WithTimeout(ctx, 45*time.Second)
	defer batchCancel()

	tBatch := time.Now()
	fmt.Printf("Submitting %d transactions for ledger %s (batch size %d, concurrency %d)\n", len(inputs), ledger.ID, options.BatchSize, options.Concurrency)
	results, err := txpkg.BatchTransactions(batchCtx, c, org.ID, ledger.ID, inputs, options)
	if err != nil {
		log.Printf("batch encountered errors: %v", err)
	}

	state.stepTimings[fmt.Sprintf("ledger_%s_batch", ledger.ID)] = time.Since(tBatch).String()
	state.apiCalls += len(results)

	for _, res := range results {
		if res.TransactionID != "" {
			state.reportEntities.Counts.Transactions++
			state.reportEntities.IDs.TransactionIDs = append(state.reportEntities.IDs.TransactionIDs, res.TransactionID)
		}
	}

	printSampleErrors(results)

	if err != nil {
		return results, fmt.Errorf("transaction batch failed: %w", err)
	}

	return results, nil
}

func buildAccountTransactions(state *workflowState, accounts []*models.Account, scale int, amtGen *data.AmountGenerator, routes demoRouteContext) []*models.CreateTransactionInput {
	perAccount := state.demoConfig.txPerAccountVal
	total := len(accounts) * perAccount
	inputs := make([]*models.CreateTransactionInput, 0, total)
	extAlias := fmt.Sprintf("@external/%s", state.demoConfig.assetCodeVal)

	for _, account := range accounts {
		if account == nil {
			continue
		}

		// Transaction legs address accounts by ALIAS only: the ledger's balance
		// lookup matches the alias column exactly, so an account ID is a failed
		// lookup, not a fallback identity. Skip and report alias-less accounts.
		alias := models.GetAccountAlias(*account)
		if alias == "" {
			log.Printf("skipping account %s: it has no alias, and transaction legs address accounts by alias", account.ID)
			continue
		}

		for i := 0; i < perAccount; i++ {
			sequence := state.accountTxnCounts[alias] + 1
			minor := amtGen.Normal(25.0, 10.0, scale)
			if minor <= 0 {
				minor = pow10(scale)
			}
			amountStr := formatAmountByScale(minor, int64(scale))

			tx := &models.CreateTransactionInput{
				Description:              fmt.Sprintf("Demo funding for %s #%d", alias, sequence),
				ChartOfAccountsGroupName: state.demoConfig.chartGroupVal,
				IdempotencyKey:           fmt.Sprintf("demo-%s-%05d", account.ID, sequence),
				RouteID:                  routes.transactionRouteID,
				Send: &models.SendInput{
					Asset: state.demoConfig.assetCodeVal,
					Value: amountStr,
					Source: &models.SourceInput{From: []models.FromToInput{{
						AccountAlias: extAlias,
						Amount:       models.AmountInput{Asset: state.demoConfig.assetCodeVal, Value: amountStr},
						RouteID:      stringPtrIfNotEmpty(routes.sourceRouteID),
					}}},
					Distribute: &models.DistributeInput{To: []models.FromToInput{{
						AccountAlias: alias,
						Amount:       models.AmountInput{Asset: state.demoConfig.assetCodeVal, Value: amountStr},
						RouteID:      stringPtrIfNotEmpty(routes.destinationRouteID),
					}}},
				},
				Metadata: map[string]any{
					"demo_account_id":    account.ID,
					"demo_account_alias": alias,
					"demo_sequence":      sequence,
				},
			}

			inputs = append(inputs, tx)
			state.accountTxnCounts[alias] = sequence
		}
	}

	return inputs
}

func stringPtrIfNotEmpty(value string) *string {
	if value == "" {
		return nil
	}

	return &value
}

func shortID(id string) string {
	if len(id) <= 8 {
		return id
	}

	return id[:8]
}

// generateFinalReport writes the JSON/HTML artifacts and the entity manifest.
//
// results is empty on a V2-only run, which is a supported shape rather than a
// degenerate one: everything here works off state.reportEntities, and the
// batch-specific summary is skipped rather than printed as a row of zeros.
func generateFinalReport(ctx context.Context, c *midaz.Client, state *workflowState, org *models.Organization, ledger *models.Ledger, results []txpkg.BatchResult, accounts []*models.Account) {
	summary := txpkg.GetBatchSummary(results)
	state.reportEntities.Counts.Transactions = summary.SuccessCount

	reportDataSummary := buildReportDataSummary(state, accounts, summary.SuccessCount)
	fetchAccountBalances(ctx, c, state, org.ID, ledger.ID, accounts, reportDataSummary)

	report := createGenerationReport(ctx, c, results, state, org.ID, ledger.ID, reportDataSummary)
	saveReportFiles(report, state.reportEntities.IDs)

	if len(results) > 0 {
		printBatchSummary(summary)
	}
}

func buildReportDataSummary(state *workflowState, accounts []*models.Account, successCount int) *txpkg.ReportDataSummary {
	reportDataSummary := &txpkg.ReportDataSummary{
		TransactionVolumeByAccount: map[string]int{},
		AccountDistributionByType:  map[string]int{},
		AssetUsage:                 map[string]int{},
		BalanceSummaries:           map[string]map[string]any{},
	}

	totalGenerated := 0
	for alias, count := range state.accountTxnCounts {
		reportDataSummary.TransactionVolumeByAccount[alias] = count
		totalGenerated += count
	}

	for _, account := range accounts {
		if account == nil {
			continue
		}

		reportDataSummary.AccountDistributionByType[strings.ToUpper(account.Type)]++
	}

	if totalGenerated == 0 {
		totalGenerated = successCount
	}
	reportDataSummary.AssetUsage[state.demoConfig.assetCodeVal] = totalGenerated

	return reportDataSummary
}

func fetchAccountBalances(ctx context.Context, c *midaz.Client, state *workflowState, orgID, ledgerID string, accounts []*models.Account, reportDataSummary *txpkg.ReportDataSummary) {
	balancesFetched := 0

	for _, account := range accounts {
		if account == nil {
			continue
		}

		if balancesFetched >= 2 {
			break
		}

		alias := models.GetAccountAlias(*account)
		if alias == "" {
			alias = account.ID
		}

		// There is no by-account balance read; list the account's balances and
		// take the first (an account has one default balance per asset).
		// On /v2 the account-scoped balance read lives on Balances, not on
		// Accounts — /v1 spells it on both, /v2 spells it once.
		balances, err := c.V2.Balances.ListAccountBalances(ctx, orgID, ledgerID, account.ID, models.BalancesListOpts{})
		if err != nil || balances == nil || len(balances.Items) == 0 {
			continue
		}

		bal := balances.Items[0]

		state.apiCalls++
		reportDataSummary.BalanceSummaries[alias] = map[string]any{
			"asset":     bal.AssetCode,
			"available": bal.Available,
			"onHold":    bal.OnHold,
		}
		balancesFetched++
	}
}

func createGenerationReport(ctx context.Context, c *midaz.Client, results []txpkg.BatchResult, state *workflowState, orgID, ledgerID string, reportDataSummary *txpkg.ReportDataSummary) *txpkg.GenerationReport {
	report := txpkg.NewGenerationReport(results, "mass-demo-generator", map[string]any{
		"org":    orgID,
		"ledger": ledgerID,
	})

	// This stays BEST-EFFORT, and the reason is the metric, not the risk of a
	// false positive.
	//
	// The checker's InternalNetTotal deliberately EXCLUDES every external
	// account (type "external", or an alias starting with "@external/")
	// (integrity.updateInternalNetTotal), so it
	// measures net value injected into the ledger from outside it — not whether
	// the ledger balances. Across ALL accounts a double-entry ledger nets to
	// zero by construction; once the external account is removed from the sum,
	// any funded ledger nets to a positive number.
	//
	// This generator funds every account from @external/<asset>. So a
	// SUCCESSFUL run always reports doubleEntryBalanced=false, and promoting
	// that to a fatal error would fail every run that worked. The name is what
	// misleads: the field is an injected-value total wearing a balance label.
	//
	// The real money-path assertion lives in the V2 phase (runV2TransactionProof),
	// which asserts exact expected balances and IS fatal.
	chk := integrity.NewChecker(c.Entity)
	if br, err := chk.GenerateLedgerReport(ctx, orgID, ledgerID); err == nil {
		for alias, summary := range br.ToSummaryMap() {
			reportDataSummary.BalanceSummaries[alias] = summary
		}
		fmt.Println("Integrity: generated balance summary (per asset)")
	} else {
		fmt.Printf("Integrity check skipped: %v\n", err)
	}

	report.Entities = &state.reportEntities
	report.StepTimings = state.stepTimings
	report.APIStats = &txpkg.ReportAPIStats{APICalls: state.apiCalls}
	report.DataSummary = reportDataSummary

	return report
}

func saveReportFiles(report *txpkg.GenerationReport, ids txpkg.ReportEntityIDs) {
	if err := report.SaveJSON("./mass-demo-report.json", true); err != nil {
		log.Printf("failed to save report: %v", err)
	}

	if err := report.SaveHTML("./mass-demo-report.html"); err != nil {
		log.Printf("failed to save HTML report: %v", err)
	}

	idsPath := "./mass-demo-entities.json"
	if err := saveEntitiesIDs(idsPath, ids); err != nil {
		log.Printf("warning: failed to save entity IDs: %v", err)
	} else {
		fmt.Println("Entity IDs saved:", idsPath)
	}
}

func printBatchSummary(summary txpkg.BatchSummary) {
	fmt.Printf("Batch summary: total=%d success=%d errors=%d successRate=%.1f%% tps=%.2f\n",
		summary.TotalTransactions, summary.SuccessCount, summary.ErrorCount, summary.SuccessRate, summary.TransactionsPerSecond)
}

func printSampleErrors(results []txpkg.BatchResult) {
	sample := 0

	for _, r := range results {
		if r.Error != nil {
			sample++
			log.Printf("sample error [%d]: %v", sample, r.Error)

			if sample >= 5 {
				break
			}
		}
	}
}

func saveEntitiesIDs(path string, ids txpkg.ReportEntityIDs) error {
	entityData, err := json.MarshalIndent(ids, "", "  ")
	if err != nil {
		return err
	}

	return os.WriteFile(path, entityData, 0o600)
}

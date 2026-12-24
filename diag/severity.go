package diag

import (
	"fmt"
	"sort"
)

// rule is what a code says about itself apart from its message: how serious
// a diagnostic with the code is, and whether strict validation raises it.
type rule struct {
	severity Severity
	// strict marks a warning that strict validation reports as an error:
	// the input breaks a MUST of the specification and has a recovery.
	strict bool
}

// rules has one entry for every code of this package. It is the one place
// that says how serious a code is: the validator takes its strict codes
// from it, and the generated list of codes (docs/diagnostics.md) its
// severities. The doc comment of a code in codes.go says the same for a
// reader, and a test compares the two.
var rules = map[Code]rule{
	// The document package: a file refused before any KCP rule is applied.
	TooLarge:                {severity: SeverityError},
	NotUTF8:                 {severity: SeverityError},
	BOMPresent:              {severity: SeverityError},
	InvalidYAML:             {severity: SeverityError},
	EmptyDocument:           {severity: SeverityError},
	MultipleDocuments:       {severity: SeverityError},
	UnsupportedTag:          {severity: SeverityError},
	DuplicateKey:            {severity: SeverityError},
	NonScalarKey:            {severity: SeverityError},
	MergeKey:                {severity: SeverityError},
	AliasCycle:              {severity: SeverityError},
	TooManyNodes:            {severity: SeverityError},
	TooDeep:                 {severity: SeverityError},
	ExpandedTooLarge:        {severity: SeverityError},
	UnsupportedLineBreak:    {severity: SeverityError},
	YAMLVersionUnsupported:  {severity: SeverityError},
	TagDirectiveUnsupported: {severity: SeverityError},

	// The manifest package: findings made while the typed model is built.
	RootNotMapping:       {severity: SeverityError},
	WrongType:            {severity: SeverityWarning},
	NearMissField:        {severity: SeverityWarning},
	PathAbsolute:         {severity: SeverityError},
	PathEscapesRoot:      {severity: SeverityError},
	PathBackslash:        {severity: SeverityError},
	PathHasScheme:        {severity: SeverityError},
	PathPercentEncoded:   {severity: SeverityError},
	PathControlCharacter: {severity: SeverityError},
	TooManyUnits:         {severity: SeverityError},
	DiagnosticsTruncated: {severity: SeverityInfo},

	// The validate package.
	ProjectMissing:                     {severity: SeverityError},
	UnitsMissing:                       {severity: SeverityError},
	UnitsEmpty:                         {severity: SeverityError},
	KCPVersionMissing:                  {severity: SeverityWarning},
	KCPVersionUnknown:                  {severity: SeverityWarning},
	VersionNotSemver:                   {severity: SeverityWarning},
	InvalidDate:                        {severity: SeverityWarning},
	ValidatedInFuture:                  {severity: SeverityWarning},
	UnitIDMissing:                      {severity: SeverityError},
	UnitPathMissing:                    {severity: SeverityError},
	UnitIntentMissing:                  {severity: SeverityError},
	UnitAudienceMissing:                {severity: SeverityError},
	UnitAudienceEmpty:                  {severity: SeverityWarning},
	ListEntryDuplicate:                 {severity: SeverityWarning},
	UnitScopeInvalid:                   {severity: SeverityError},
	UnitScopeDefaulted:                 {severity: SeverityInfo},
	UnitIDPattern:                      {severity: SeverityWarning, strict: true},
	DuplicateUnitID:                    {severity: SeverityWarning, strict: true},
	AliasPattern:                       {severity: SeverityWarning, strict: true},
	AliasCollision:                     {severity: SeverityWarning, strict: true},
	TooManyAliases:                     {severity: SeverityWarning},
	TriggerTooLong:                     {severity: SeverityWarning, strict: true},
	TooManyTriggers:                    {severity: SeverityWarning, strict: true},
	TriggerEmpty:                       {severity: SeverityWarning},
	TriggerDuplicate:                   {severity: SeverityWarning},
	NotForStrictWithoutNotFor:          {severity: SeverityWarning},
	DeprecatedWithoutSuccessor:         {severity: SeverityWarning},
	ContentHashMalformed:               {severity: SeverityError},
	ContentHashAlgorithm:               {severity: SeverityError},
	ContentHashLength:                  {severity: SeverityWarning},
	SummaryUnitMissing:                 {severity: SeverityWarning},
	SummaryNotAnnounced:                {severity: SeverityWarning},
	ChunkIndexOutOfRange:               {severity: SeverityWarning},
	NegativeValue:                      {severity: SeverityWarning},
	RequiredFieldMissing:               {severity: SeverityWarning},
	HTTPSRequired:                      {severity: SeverityWarning},
	UnknownKind:                        {severity: SeverityWarning},
	UnknownAudience:                    {severity: SeverityWarning},
	UnknownFormat:                      {severity: SeverityWarning},
	UnknownUpdateFrequency:             {severity: SeverityWarning},
	UnknownIndexingMode:                {severity: SeverityWarning},
	UnknownAccess:                      {severity: SeverityWarning},
	UnknownSensitivity:                 {severity: SeverityWarning},
	UnknownHintValue:                   {severity: SeverityWarning},
	UnknownContentStructureValue:       {severity: SeverityWarning},
	UnknownRelationshipType:            {severity: SeverityWarning},
	UnknownAuthorityValue:              {severity: SeverityWarning},
	UnknownAuthorityLevel:              {severity: SeverityWarning},
	UnknownVerificationStatus:          {severity: SeverityWarning},
	UnknownDiscoverySource:             {severity: SeverityWarning},
	UnknownStepValue:                   {severity: SeverityWarning},
	UnknownValue:                       {severity: SeverityWarning},
	DanglingDependsOn:                  {severity: SeverityWarning},
	DependsOnCycle:                     {severity: SeverityInfo},
	DanglingRelationship:               {severity: SeverityWarning},
	DanglingReference:                  {severity: SeverityWarning},
	IncludedReferenceUnchecked:         {severity: SeverityInfo},
	TemporalSupersededCycle:            {severity: SeverityError},
	TemporalWindowEmpty:                {severity: SeverityWarning},
	TemporalExpired:                    {severity: SeverityWarning},
	TemporalExpiryNotChecked:           {severity: SeverityInfo},
	RumoredConfidenceCeiling:           {severity: SeverityError},
	ConfidenceOutsideBand:              {severity: SeverityWarning},
	ConfidenceOutOfRange:               {severity: SeverityWarning},
	VerifiedWithoutVerifiedBy:          {severity: SeverityWarning},
	VerifiedAtUnexpected:               {severity: SeverityWarning},
	AuthScopeWithoutRestricted:         {severity: SeverityWarning},
	AuthBlockMissing:                   {severity: SeverityWarning},
	AuthOnlyNone:                       {severity: SeverityWarning},
	AuthNoRecognisedMethod:             {severity: SeverityWarning},
	VisibilityConditionIncomplete:      {severity: SeverityWarning},
	AttestationNotRequired:             {severity: SeverityWarning},
	LoadEligibleWrongKind:              {severity: SeverityError},
	EligibleSkillWithoutActionScope:    {severity: SeverityError},
	DenyEmpty:                          {severity: SeverityWarning},
	DenyOverlapsAllow:                  {severity: SeverityWarning},
	ListEntryMalformed:                 {severity: SeverityError},
	DenyMalformed:                      {severity: SeverityError},
	LintBudgetExceeded:                 {severity: SeverityInfo},
	PlaybookDenyMalformed:              {severity: SeverityError},
	PlaybookWithoutSteps:               {severity: SeverityError},
	StepWithoutUsesOrAction:            {severity: SeverityError},
	DuplicateStepID:                    {severity: SeverityError},
	StepDependsOnUnknown:               {severity: SeverityError},
	StepDependsOnCycle:                 {severity: SeverityError},
	StepUsesUnknownUnit:                {severity: SeverityError},
	StepUsesPlaybook:                   {severity: SeverityError},
	StepUsesNeverEligible:              {severity: SeverityError},
	StepUsesNotSkill:                   {severity: SeverityWarning},
	StepSelfNullified:                  {severity: SeverityWarning},
	EligiblePlaybookInlineStep:         {severity: SeverityError},
	EligiblePlaybookIneligibleStep:     {severity: SeverityError},
	PlaybookIneligibleStep:             {severity: SeverityWarning},
	PlaybookInlineSteps:                {severity: SeverityInfo},
	PlaybookScopeUnverified:            {severity: SeverityInfo},
	CharterWrongKind:                   {severity: SeverityError},
	CharterIncomplete:                  {severity: SeverityError},
	CharterNeverEmpty:                  {severity: SeverityError},
	CharterProposeNeverOverlap:         {severity: SeverityError},
	DuplicateCharterRuleID:             {severity: SeverityError},
	CharterPersonaInText:               {severity: SeverityWarning},
	DuplicateTaskTypeID:                {severity: SeverityError},
	DuplicateAgentID:                   {severity: SeverityError},
	AuthorityCeilingUndeclared:         {severity: SeverityWarning},
	GrantCeilingMandatorySourceMissing: {severity: SeverityError},
	GrantSourceNotExactlyOne:           {severity: SeverityError},
	GrantSourceUnknownRef:              {severity: SeverityError},
	GrantCeilingCycle:                  {severity: SeverityError},
	DelegationDepthExceedsRoot:         {severity: SeverityError},
	DelegationRelaxed:                  {severity: SeverityWarning},
	ApprovalMechanismInvalid:           {severity: SeverityError},
	ComplianceSensitivityInvalid:       {severity: SeverityError},
	ManifestRefIDInvalid:               {severity: SeverityError},
	ManifestRefIDDuplicate:             {severity: SeverityError},
	ManifestRefURLInvalid:              {severity: SeverityError},
	ManifestRefSupersededCycle:         {severity: SeverityError},
	UnknownManifestRef:                 {severity: SeverityWarning},
	PrivateAddress:                     {severity: SeverityWarning},
	ContextEmpty:                       {severity: SeverityWarning},
	AgentIdentityIncomplete:            {severity: SeverityWarning},
	ExternalRelationshipLocal:          {severity: SeverityWarning},
	DuplicateIncludePrefix:             {severity: SeverityWarning},
	CompositionTargetUnknown:           {severity: SeverityWarning},
	ServingNotHTTPS:                    {severity: SeverityError},

	// The file system rules of the validate package.
	PathNotFound:               {severity: SeverityWarning},
	PathIsDirectory:            {severity: SeverityWarning},
	PathNotDirectory:           {severity: SeverityWarning},
	PathSymlink:                {severity: SeverityWarning},
	PathSymlinkEscapesRoot:     {severity: SeverityError},
	PathNotRegular:             {severity: SeverityError},
	PathUnreadable:             {severity: SeverityWarning},
	PathCaseMismatch:           {severity: SeverityWarning},
	PathNameMismatch:           {severity: SeverityWarning},
	PathAmbiguous:              {severity: SeverityWarning},
	PathNotPortable:            {severity: SeverityWarning},
	DuplicateUnitPath:          {severity: SeverityWarning},
	UnitNamesManifest:          {severity: SeverityWarning},
	ContentHashMismatch:        {severity: SeverityError},
	HashCoversManifest:         {severity: SeverityError},
	ContentHashNotVerified:     {severity: SeverityError},
	HashCoversVCSMetadata:      {severity: SeverityWarning},
	SizeBytesMismatch:          {severity: SeverityWarning},
	SignatureFileMissing:       {severity: SeverityWarning},
	SignatureNotDeclared:       {severity: SeverityWarning},
	SignatureEnvelopeMalformed: {severity: SeverityError},
	SignatureKeyIDMismatch:     {severity: SeverityWarning},
	RootUnusable:               {severity: SeverityError},
	FileChecksSkipped:          {severity: SeverityInfo},

	// The federation package.
	FederationCompositionNotRead: {severity: SeverityWarning},
	GovernedAttestationWeaker:    {severity: SeverityWarning},

	// The query package.
	FederationScopeLocal:   {severity: SeverityWarning},
	FederationScopePartial: {severity: SeverityWarning},
	ManifestNotForMatch:    {severity: SeverityWarning},

	// codes_sync.go
	SyncManifestInvalid:      {severity: SeverityError},
	SyncClockInvalid:         {severity: SeverityError},
	SyncResultInvalid:        {severity: SeverityError},
	SyncNotEditable:          {severity: SeverityError},
	SyncUnitSkipped:          {severity: SeverityWarning},
	SyncEstimateKept:         {severity: SeverityInfo},
	SyncEstimateStale:        {severity: SeverityWarning},
	SyncReviewMarkerUnknown:  {severity: SeverityWarning},
	SyncContentCRLF:          {severity: SeverityWarning},
	SyncTotalIncomplete:      {severity: SeverityInfo},
	SyncTotalNotComputed:     {severity: SeverityWarning},
	SyncCompositionNotSynced: {severity: SeverityInfo},
	AcceptRefused:            {severity: SeverityError},
	AcceptUnitUnknown:        {severity: SeverityError},
	AcceptUnitRepeated:       {severity: SeverityError},
	AcceptContentMissing:     {severity: SeverityError},
	AcceptDigestMismatch:     {severity: SeverityError},
	AcceptDiscoveryKept:      {severity: SeverityInfo},
	DraftFieldKept:           {severity: SeverityInfo},
	DraftDiscoveryKept:       {severity: SeverityWarning},
	SummaryNotSupported:      {severity: SeverityError},
	SummaryUnitConflict:      {severity: SeverityError},
	SummaryLimitsDiffer:      {severity: SeverityError},

	// codes_drift.go
	ComputedFieldAbsent: {severity: SeverityError},
	ComputedFieldStale:  {severity: SeverityError},
	UnlistedFile:        {severity: SeverityError},
	UnitStale:           {severity: SeverityError},
	UnitNotReviewed:     {severity: SeverityWarning},
	UnitContentChanged:  {severity: SeverityWarning},
	SignatureStale:      {severity: SeverityError},
	SignatureNotChecked: {severity: SeverityInfo},

	// codes_eval.go
	EvalFieldUnknown:  {severity: SeverityError},
	EvalCasesMissing:  {severity: SeverityError},
	EvalTooManyCases:  {severity: SeverityError},
	EvalCaseInvalid:   {severity: SeverityError},
	EvalCaseDuplicate: {severity: SeverityError},
	EvalUnitUnknown:   {severity: SeverityError},
	EvalNotEditable:   {severity: SeverityError},

	// codes_render.go
	RenderTierFailed:            {severity: SeverityError},
	RenderDecisionMismatch:      {severity: SeverityError},
	RenderManifestInvalid:       {severity: SeverityError},
	RenderCompositionUnresolved: {severity: SeverityError},
	RenderOptionInvalid:         {severity: SeverityError},
	RenderTooLarge:              {severity: SeverityError},
	RenderHashBudgetExceeded:    {severity: SeverityError},
	RenderCancelled:             {severity: SeverityError},
	UnitTierBelowTrusted:        {severity: SeverityInfo},
	UnitHashRequired:            {severity: SeverityInfo},
	UnitDeprecated:              {severity: SeverityInfo},
	UnitOutsideValidity:         {severity: SeverityInfo},
	UnitValidityNotJudged:       {severity: SeverityInfo},
	UnitSuperseded:              {severity: SeverityInfo},
	UnitSensitivityNotCleared:   {severity: SeverityInfo},
	UnitReadDenied:              {severity: SeverityInfo},
	UnitApprovalRequired:        {severity: SeverityInfo},
	UnitRestrictionNotCleared:   {severity: SeverityInfo},
	UnitIncludeUnverified:       {severity: SeverityInfo},
	UnitIncludeGrant:            {severity: SeverityInfo},
	UnitHeldForReview:           {severity: SeverityInfo},

	// codes_composition.go
	CompositionCycle:             {severity: SeverityError},
	CompositionTooDeep:           {severity: SeverityError},
	CompositionTooManyIncludes:   {severity: SeverityError},
	CompositionTooManyUnits:      {severity: SeverityError},
	CompositionTooManyReferences: {severity: SeverityError},
	CompositionTooLarge:          {severity: SeverityError},
	CompositionCancelled:         {severity: SeverityError},
	CompositionRemoteUnsupported: {severity: SeverityError},
	CompositionSourceNotFound:    {severity: SeverityError},
	CompositionSourceUnreadable:  {severity: SeverityError},
	CompositionSourceInvalid:     {severity: SeverityError},
	CompositionEntryMalformed:    {severity: SeverityError},
	CompositionPrefixInvalid:     {severity: SeverityError},
	CompositionPrefixConflict:    {severity: SeverityError},
	CompositionIDInvalid:         {severity: SeverityError},
	CompositionIntegrityFailed:   {severity: SeverityError},
	CompositionIncludeUnverified: {severity: SeverityInfo},
	CompositionIncludeFailed:     {severity: SeverityWarning},
	CompositionSignerNotChecked:  {severity: SeverityWarning},
	CompositionIDCollision:       {severity: SeverityWarning},
	CompositionAliasCollision:    {severity: SeverityWarning},
	CompositionLocalReplaces:     {severity: SeverityInfo},
	CompositionOverrideWidens:    {severity: SeverityWarning},
	CompositionExcludeReferenced: {severity: SeverityWarning},
	CompositionAttestationLost:   {severity: SeverityError},
	CompositionRootNotCarried:    {severity: SeverityWarning},
	CompositionExternalDropped:   {severity: SeverityWarning},

	// codes.go
	NotForUnreadable:      {severity: SeverityWarning},
	BudgetEstimateMissing: {severity: SeverityWarning},
	ValidityUnreadable:    {severity: SeverityWarning},
	IndexUnitUnknown:      {severity: SeverityWarning},
	IndexVectorStale:      {severity: SeverityWarning},
	IndexVectorDenied:     {severity: SeverityWarning},
	QuestionHeldBack:      {severity: SeverityWarning},
}

// DefaultSeverity returns the severity of a diagnostic with the given code
// when validation is not strict. known is false for a code this package
// does not declare; the severity is then SeverityError, so that a caller
// who ignores known fails closed.
func DefaultSeverity(code Code) (severity Severity, known bool) {
	r, known := rules[code]
	if !known {
		return SeverityError, false
	}
	return r.severity, true
}

// RaisedByStrict reports whether strict validation raises the code from a
// warning to an error. These are the warnings for input that breaks a MUST
// of the specification and that a consumer recovers from (finding R1).
func RaisedByStrict(code Code) bool { return rules[code].strict }

// StrictSeverity returns the severity of a diagnostic with the given code
// under strict validation: SeverityError for a code RaisedByStrict names,
// and DefaultSeverity otherwise.
func StrictSeverity(code Code) (severity Severity, known bool) {
	r, known := rules[code]
	switch {
	case !known, r.strict:
		return SeverityError, known
	}
	return r.severity, true
}

// Codes returns every code this package declares, sorted.
func Codes() []Code {
	codes := make([]Code, 0, len(rules))
	for code := range rules {
		codes = append(codes, code)
	}
	sort.Slice(codes, func(i, j int) bool { return codes[i] < codes[j] })
	return codes
}

// ParseSeverity reads "info", "warning" or "error", the names String
// returns. Any other text is refused: a severity that cannot be read must
// not become one by default.
func ParseSeverity(name string) (Severity, error) {
	for _, s := range []Severity{SeverityInfo, SeverityWarning, SeverityError} {
		if s.String() == name {
			return s, nil
		}
	}
	return SeverityError, fmt.Errorf("diag: %q is not a severity (info, warning, error)", Clip(name, MaxValueLength))
}

// UnmarshalText reads a severity from its name, the inverse of MarshalText,
// so that a Diagnostic written as JSON can be read back.
func (s *Severity) UnmarshalText(text []byte) error {
	parsed, err := ParseSeverity(string(text))
	if err != nil {
		return err
	}
	*s = parsed
	return nil
}

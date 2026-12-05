// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 alibaba/open-code-review Contributors

package group

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"sync"

	"github.com/alibaba/open-code-review/internal/gitcmd"
	"github.com/alibaba/open-code-review/internal/model"
)

// MemberReviewRequest is one ordinary review. Background is an ownership note.
// It does not include sibling checkout paths.
type MemberReviewRequest struct {
	GroupName  string
	Background string
	Member     PinnedMember
}

// MemberReviewResult is the comments and session of one member review.
type MemberReviewResult struct {
	SessionID string
	Comments  []model.LlmComment
}

// MemberReviewer reviews one pinned range with the existing review pipeline.
type MemberReviewer interface {
	Review(ctx context.Context, req MemberReviewRequest) (MemberReviewResult, error)
}

// ContractRequest is the staged group the contract task may read.
type ContractRequest struct {
	Workspace     string
	Name          string
	Context       string
	AtomicRollout bool
	Members       []PinnedMember
	Findings      []MemberFinding
}

// ContractReviewer runs the contract task. It does not review files.
type ContractReviewer interface {
	Review(ctx context.Context, req ContractRequest) (Submission, error)
}

// Options selects a manifest and the two reviewers a run calls.
type Options struct {
	ManifestPath string
	ResumeID     string
	StateDir     string
	Git          *gitcmd.Runner
	Members      MemberReviewer
	Contract     ContractReviewer
	// MemberConcurrency is how many member reviews run at once.
	// Zero runs every pending member together.
	MemberConcurrency int
}

// LoadPreview resolves the manifest and lists each member's changed files.
// It does not check out worktrees and does not call a model.
func LoadPreview(ctx context.Context, manifestPath string, runner *gitcmd.Runner) (*Preview, error) {
	manifest, members, err := prepare(ctx, manifestPath, runner)
	if err != nil {
		return nil, err
	}
	return &Preview{
		Name:          manifest.Name,
		Context:       manifest.Context,
		AtomicRollout: manifest.AtomicRollout,
		Members:       members,
	}, nil
}

// Run reviews every member, then runs the contract task. Member reviews run
// concurrently. A member failure returns no result. The group id is set on
// the error so the run can be resumed.
func Run(ctx context.Context, opts Options) (*Result, error) {
	if opts.Members == nil || opts.Contract == nil {
		return nil, fmt.Errorf("group review requires a member reviewer and a contract reviewer")
	}
	manifest, members, err := prepare(ctx, opts.ManifestPath, opts.Git)
	if err != nil {
		return nil, err
	}
	st, err := openStore(opts.StateDir)
	if err != nil {
		return nil, err
	}
	state, err := begin(st, opts, manifest, members)
	if err != nil {
		return nil, err
	}
	applySaved(&members, state)

	runner := opts.Git
	if runner == nil {
		runner = gitcmd.New(0)
	}
	ws, err := createWorkspace(ctx, members, runner)
	if err != nil {
		return nil, &RunError{ID: state.ID, Err: err}
	}
	defer ws.Close()

	if err := reviewMembers(ctx, opts, st, &state, ws); err != nil {
		return nil, &RunError{ID: state.ID, Err: err}
	}
	findings := allFindings(ws.Members)
	if err := ws.writeInputs(manifest.Name, manifest.Context, manifest.AtomicRollout, findings); err != nil {
		return nil, &RunError{ID: state.ID, Err: err}
	}
	// Members are already saved. Persist that before the contract call so a
	// kill during the call can resume without reviewing them again. The
	// workspace itself is removed when the run returns.
	if err := checkpointContract(st, &state); err != nil {
		return nil, &RunError{ID: state.ID, Err: err}
	}
	defer func() {
		if state.Status != "contract" {
			return
		}
		state.Status = "failed"
		_ = st.Save(state)
	}()
	logProgress("group %s contract review (retry with: --resume %s)", state.ID, state.ID)
	submission, err := opts.Contract.Review(ctx, ContractRequest{
		Workspace:     ws.Root,
		Name:          manifest.Name,
		Context:       manifest.Context,
		AtomicRollout: manifest.AtomicRollout,
		Members:       ws.Members,
		Findings:      findings,
	})
	if err != nil {
		err = failContract(st, &state, err)
		logProgress("group %s %v", state.ID, err)
		return nil, &RunError{ID: state.ID, Err: err}
	}
	if err := Validate(ws.Members, findings, submission); err != nil {
		err = failContract(st, &state, err)
		logProgress("group %s %v", state.ID, err)
		return nil, &RunError{ID: state.ID, Err: err}
	}
	result := buildResult(state.ID, manifest, ws.Members, submission)
	state.Status = "completed"
	if err := st.Save(state); err != nil {
		return nil, &RunError{ID: state.ID, Err: err}
	}
	return result, nil
}

func prepare(ctx context.Context, manifestPath string, runner *gitcmd.Runner) (Manifest, []PinnedMember, error) {
	manifest, err := LoadManifest(manifestPath)
	if err != nil {
		return Manifest{}, nil, err
	}
	if runner == nil {
		runner = gitcmd.New(0)
	}
	members, err := Pin(ctx, manifest, runner)
	if err != nil {
		return Manifest{}, nil, err
	}
	if err := attachDiffs(ctx, members, runner); err != nil {
		return Manifest{}, nil, err
	}
	return manifest, members, nil
}

func begin(st store, opts Options, manifest Manifest, members []PinnedMember) (stateFile, error) {
	manifestPath, err := filepath.Abs(opts.ManifestPath)
	if err != nil {
		return stateFile{}, err
	}
	if opts.ResumeID == "" {
		id, err := newRunID()
		if err != nil {
			return stateFile{}, err
		}
		state := newState(id, manifestPath, manifest, members)
		state.Status = "running"
		if err := st.Save(state); err != nil {
			return stateFile{}, err
		}
		return state, nil
	}
	state, err := st.Load(opts.ResumeID)
	if err != nil {
		return stateFile{}, err
	}
	if err := samePins(state, members); err != nil {
		return stateFile{}, err
	}
	state.Status = "running"
	if err := st.Save(state); err != nil {
		return stateFile{}, err
	}
	return state, nil
}

func checkpointContract(st store, state *stateFile) error {
	state.Status = "contract"
	if err := st.Save(*state); err != nil {
		return fmt.Errorf("save group %s before contract review: %w", state.ID, err)
	}
	return nil
}

func failContract(st store, state *stateFile, err error) error {
	state.Status = "failed"
	if saveErr := st.Save(*state); saveErr != nil {
		err = errors.Join(err, fmt.Errorf("save group %s: %w", state.ID, saveErr))
	}
	if err == nil {
		err = ErrContract
	}
	if errors.Is(err, ErrContract) {
		return err
	}
	return fmt.Errorf("%w: %v", ErrContract, err)
}

func newState(id, manifestPath string, manifest Manifest, members []PinnedMember) stateFile {
	state := stateFile{
		ID:            id,
		Name:          manifest.Name,
		ManifestPath:  manifestPath,
		Context:       manifest.Context,
		AtomicRollout: manifest.AtomicRollout,
		Members:       map[string]memberState{},
	}
	for _, member := range members {
		state.Pins = append(state.Pins, pinRecord{
			ID: member.ID, Repo: member.Repo, BaseSHA: member.BaseSHA, HeadSHA: member.HeadSHA,
		})
		state.Members[member.ID] = memberState{Status: "pending"}
	}
	return state
}

func samePins(saved stateFile, members []PinnedMember) error {
	if len(saved.Pins) != len(members) {
		return fmt.Errorf("%w: membership changed", ErrStale)
	}
	byID := make(map[string]pinRecord, len(saved.Pins))
	for _, pin := range saved.Pins {
		byID[pin.ID] = pin
	}
	for _, member := range members {
		pin, ok := byID[member.ID]
		if !ok || pin.Repo != member.Repo || pin.BaseSHA != member.BaseSHA || pin.HeadSHA != member.HeadSHA {
			return fmt.Errorf("%w: %s moved", ErrStale, member.ID)
		}
	}
	return nil
}

func applySaved(members *[]PinnedMember, state stateFile) {
	for i := range *members {
		saved := state.Members[(*members)[i].ID]
		if saved.Status != "reviewed" {
			(*members)[i].ResumeSession = saved.SessionID
			continue
		}
		(*members)[i].SessionID = saved.SessionID
		(*members)[i].Findings = append([]MemberFinding(nil), saved.Findings...)
	}
}

// reviewMembers reviews each pending member. MemberConcurrency limits how
// many run at once; zero means all of them. A failure does not cancel a
// review that has already started, and it does not start another. Each
// finished review is saved before another may be saved, so resume can skip it.
func reviewMembers(ctx context.Context, opts Options, st store, state *stateFile, ws *Workspace) error {
	pending := make([]int, 0, len(ws.Members))
	for i := range ws.Members {
		if state.Members[ws.Members[i].ID].Status == "reviewed" {
			continue
		}
		pending = append(pending, i)
	}
	if len(pending) == 0 {
		return nil
	}
	limit := memberParallelism(opts.MemberConcurrency, len(pending))
	sem := make(chan struct{}, limit)
	var wg sync.WaitGroup
	var mu sync.Mutex
	var launchErr error
	stop := false
	errs := make([]error, len(ws.Members))

	for _, i := range pending {
		if err := ctx.Err(); err != nil {
			launchErr = err
			break
		}
		mu.Lock()
		halted := stop
		mu.Unlock()
		if halted {
			break
		}
		select {
		case sem <- struct{}{}:
		case <-ctx.Done():
			launchErr = ctx.Err()
		}
		if launchErr != nil {
			break
		}
		mu.Lock()
		halted = stop
		mu.Unlock()
		if halted || ctx.Err() != nil {
			<-sem
			if err := ctx.Err(); err != nil {
				launchErr = err
			}
			break
		}
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			defer func() { <-sem }()
			err := reviewOneMember(ctx, opts, st, state, &ws.Members[i], &mu)
			if err != nil {
				errs[i] = err
				mu.Lock()
				stop = true
				mu.Unlock()
			}
		}(i)
	}
	wg.Wait()
	return firstReviewError(errs, launchErr)
}

func memberParallelism(requested, pending int) int {
	if pending < 1 {
		return 1
	}
	if requested <= 0 || requested > pending {
		return pending
	}
	return requested
}

func firstReviewError(errs []error, fallback error) error {
	var failed []error
	for _, err := range errs {
		if err != nil {
			failed = append(failed, err)
		}
	}
	if len(failed) == 0 {
		return fallback
	}
	return errors.Join(failed...)
}

func reviewOneMember(ctx context.Context, opts Options, st store, state *stateFile, member *PinnedMember, mu *sync.Mutex) error {
	background, err := MemberBackground(state.Name, member.ID, state.Context)
	if err != nil {
		return err
	}
	result, err := opts.Members.Review(ctx, MemberReviewRequest{
		GroupName:  state.Name,
		Background: background,
		Member:     *member,
	})
	mu.Lock()
	defer mu.Unlock()
	if result.SessionID != "" {
		member.SessionID = result.SessionID
	}
	if err != nil {
		state.Members[member.ID] = memberState{
			Status:    "failed",
			SessionID: member.SessionID,
			Error:     err.Error(),
		}
		state.Status = "failed"
		_ = st.Save(*state)
		return fmt.Errorf("%w: %s: %w", ErrMemberFailed, member.ID, err)
	}
	member.Findings = stampFindings(member.ID, result.Comments)
	state.Members[member.ID] = memberState{
		Status:    "reviewed",
		SessionID: member.SessionID,
		Findings:  member.Findings,
	}
	if err := st.Save(*state); err != nil {
		return err
	}
	return nil
}

func stampFindings(memberID string, comments []model.LlmComment) []MemberFinding {
	out := make([]MemberFinding, 0, len(comments))
	for i, comment := range comments {
		if comment.Content == "" {
			continue
		}
		out = append(out, MemberFinding{
			MemberFindingID: fmt.Sprintf("%s:%d", memberID, i),
			MemberID:        memberID,
			Path:            comment.Path,
			StartLine:       comment.StartLine,
			EndLine:         comment.EndLine,
			Content:         comment.Content,
			Severity:        comment.Severity,
			Category:        comment.Category,
		})
	}
	return out
}

func allFindings(members []PinnedMember) []MemberFinding {
	var out []MemberFinding
	for _, member := range members {
		out = append(out, member.Findings...)
	}
	if out == nil {
		out = []MemberFinding{}
	}
	return out
}

func buildResult(id string, manifest Manifest, members []PinnedMember, sub Submission) *Result {
	result := &Result{
		SchemaVersion:  SchemaVersion,
		ID:             id,
		Name:           manifest.Name,
		AtomicRollout:  manifest.AtomicRollout,
		Findings:       sub.Findings,
		Reconciliation: sub.Reconciliation,
	}
	if result.Findings == nil {
		result.Findings = []Finding{}
	}
	if result.Reconciliation == nil {
		result.Reconciliation = []Reconciliation{}
	}
	for _, member := range members {
		result.Members = append(result.Members, ResultMember{
			ID:        member.ID,
			Repo:      member.Repo,
			BaseSHA:   member.BaseSHA,
			HeadSHA:   member.HeadSHA,
			SessionID: member.SessionID,
		})
	}
	return result
}

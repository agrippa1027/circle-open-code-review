// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 alibaba/open-code-review Contributors

package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/alibaba/open-code-review/internal/config/template"
	"github.com/alibaba/open-code-review/internal/group"
	"github.com/alibaba/open-code-review/internal/llm"
	"github.com/spf13/cobra"
)

type groupOptions struct {
	manifest          string
	resume            string
	outputFormat      string
	outputPath        string
	provider          string
	model             string
	effort            string
	concurrency       int
	memberConcurrency int
	concurrentTimeout int
	maxTools          int
	maxGitProcs       int
	maxTokens         int
	maxTokensBudget   int
	contractMaxTokens int
	rulePath          string
	excludes          string
}

var groupOpts groupOptions

var groupCmd = &cobra.Command{
	Use:   "group",
	Short: "Review a pinned group of repositories",
	Long: `Review related changes across repositories without merging them.

A group runs an ordinary review of each pinned member, then one contract task
that compares those diffs. Member reviews run at the same time. ocr review is
not given the other checkouts.`,
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		return cmd.Help()
	},
}

var groupPreviewCmd = &cobra.Command{
	Use:     "preview",
	Short:   "Show the pinned members and changed files",
	Args:    cobra.NoArgs,
	Example: `  ocr group preview --manifest onboarding.json`,
	RunE: func(cmd *cobra.Command, args []string) error {
		if err := validateGroupOptions(&groupOpts, false); err != nil {
			return err
		}
		return executeGroupPreview(cmd.Context(), groupOpts)
	},
}

var groupReviewCmd = &cobra.Command{
	Use:   "review",
	Short: "Review each member, then compare their contracts",
	Args:  cobra.NoArgs,
	Example: `  ocr group review --manifest onboarding.json --format json --output result.json
  ocr group review --manifest onboarding.json --resume <group-id>`,
	RunE: func(cmd *cobra.Command, args []string) error {
		if err := validateGroupOptions(&groupOpts, true); err != nil {
			return err
		}
		return executeGroupReview(cmd.Context(), groupOpts)
	},
}

func init() {
	groupCmd.AddCommand(groupPreviewCmd, groupReviewCmd)
	for _, cmd := range []*cobra.Command{groupPreviewCmd, groupReviewCmd} {
		cmd.Flags().StringVar(&groupOpts.manifest, "manifest", "", "path to the group manifest")
		_ = cmd.MarkFlagRequired("manifest")
		addOutputPathFlag(cmd, &groupOpts.outputPath)
	}
	groupReviewCmd.Flags().StringVar(&groupOpts.resume, "resume", "", "resume a group run by id")
	groupReviewCmd.Flags().StringVarP(&groupOpts.outputFormat, "format", "f", "text", "output format: text or json")
	groupReviewCmd.Flags().StringVar(&groupOpts.provider, "provider", "", "override configured LLM provider for this run")
	groupReviewCmd.Flags().StringVar(&groupOpts.model, "model", "", "override LLM model for this run")
	groupReviewCmd.Flags().StringVar(&groupOpts.effort, "effort", "", "review effort: low, medium, or high")
	groupReviewCmd.Flags().StringVar(&groupOpts.rulePath, "rule", "", "path to JSON file with system review rules")
	groupReviewCmd.Flags().StringVar(&groupOpts.excludes, "exclude", "", "comma-separated gitignore-style patterns to exclude")
	groupReviewCmd.Flags().IntVar(&groupOpts.concurrency, "concurrency", 8, "max concurrent subtasks in each member review")
	groupReviewCmd.Flags().IntVar(&groupOpts.memberConcurrency, "member-concurrency", 0, "max member reviews at once (0 = every member). --concurrency still limits subtasks inside each member")
	groupReviewCmd.Flags().IntVar(&groupOpts.concurrentTimeout, "timeout", 15, "concurrent task budget in minutes for each member review")
	groupReviewCmd.Flags().IntVar(&groupOpts.maxTools, "max-tools", 0, "max tool call rounds per subtask (0 = template default)")
	groupReviewCmd.Flags().IntVar(&groupOpts.maxGitProcs, "max-git-procs", 16, "max concurrent git subprocesses")
	groupReviewCmd.Flags().IntVar(&groupOpts.maxTokens, "max-tokens", 0, "per-group prompt token ceiling for each member review")
	groupReviewCmd.Flags().IntVar(&groupOpts.maxTokensBudget, "max-tokens-budget", 0, "token budget for each member review (0 = unlimited)")
	groupReviewCmd.Flags().IntVar(&groupOpts.contractMaxTokens, "contract-max-tokens", 0, "max tokens for each contract-task request (0 = client default)")
	groupPreviewCmd.Flags().StringVarP(&groupOpts.outputFormat, "format", "f", "text", "output format: text or json")
}

func validateGroupOptions(opts *groupOptions, review bool) error {
	if strings.TrimSpace(opts.manifest) == "" {
		return fmt.Errorf("--manifest is required")
	}
	format, err := validateGroupFormat(opts.outputFormat)
	if err != nil {
		return err
	}
	opts.outputFormat = format
	if review && opts.contractMaxTokens < 0 {
		return fmt.Errorf("--contract-max-tokens must be a non-negative integer")
	}
	if review && opts.memberConcurrency < 0 {
		return fmt.Errorf("--member-concurrency must be a non-negative integer")
	}
	return nil
}

func validateGroupFormat(format string) (string, error) {
	if format == "" {
		return "text", nil
	}
	switch strings.ToLower(strings.TrimSpace(format)) {
	case "text", "json":
		return strings.ToLower(strings.TrimSpace(format)), nil
	case "sarif":
		return "", fmt.Errorf("group review does not emit SARIF; a finding may span repositories")
	default:
		return "", fmt.Errorf("invalid --format value %q: must be 'text' or 'json'", format)
	}
}

func executeGroupPreview(ctx context.Context, opts groupOptions) error {
	out, closeOut, err := resolveOutputWriter(opts.outputPath, opts.outputFormat)
	if err != nil {
		return err
	}
	defer closeOut()
	preview, err := group.LoadPreview(ctx, opts.manifest, nil)
	if err != nil {
		return err
	}
	return writeGroupPreview(out, opts.outputFormat, preview)
}

func executeGroupReview(ctx context.Context, opts groupOptions) error {
	out, closeOut, err := resolveOutputWriter(opts.outputPath, opts.outputFormat)
	if err != nil {
		return err
	}
	defer closeOut()
	members, contract, err := newGroupReviewers(ctx, opts)
	if err != nil {
		return err
	}
	result, err := group.Run(ctx, group.Options{
		ManifestPath:      opts.manifest,
		ResumeID:          opts.resume,
		Members:           members,
		Contract:          contract,
		MemberConcurrency: opts.memberConcurrency,
	})
	if err != nil {
		var runErr *group.RunError
		if errors.As(err, &runErr) && runErr.ID != "" {
			fmt.Fprintf(os.Stderr, "[ocr] group %s (retry with: --resume %s)\n", runErr.ID, runErr.ID)
		}
		return err
	}
	fmt.Fprintf(os.Stderr, "[ocr] group %s\n", result.ID)
	return writeGroupResult(out, opts.outputFormat, result)
}

// newGroupReviewers is replaced in tests so the command can be exercised
// without a model. Production uses the existing review pipeline and a
// separate contract task.
var newGroupReviewers = func(ctx context.Context, opts groupOptions) (group.MemberReviewer, group.ContractReviewer, error) {
	tpl := &template.Template{}
	rt, err := loadLLMRuntime(tpl, llm.ResolveOptions{
		Provider: opts.provider,
		Model:    opts.model,
		Context:  ctx,
	})
	if err != nil {
		return nil, nil, err
	}
	return memberReviewer{opts: opts}, group.ContractLLM{
		Client:    rt.Client,
		Model:     rt.Model,
		MaxTokens: opts.contractMaxTokens,
	}, nil
}

func writeGroupPreview(out io.Writer, format string, preview *group.Preview) error {
	if format == "json" {
		raw, err := json.MarshalIndent(preview, "", "  ")
		if err != nil {
			return err
		}
		_, err = fmt.Fprintf(out, "%s\n", raw)
		return err
	}
	_, err := io.WriteString(out, group.FormatPreview(preview))
	return err
}

func writeGroupResult(out io.Writer, format string, result *group.Result) error {
	if format == "json" {
		raw, err := json.MarshalIndent(result, "", "  ")
		if err != nil {
			return err
		}
		_, err = fmt.Fprintf(out, "%s\n", raw)
		return err
	}
	_, err := io.WriteString(out, group.FormatResult(result))
	return err
}

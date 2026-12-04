// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 alibaba/open-code-review Contributors

package main

import (
	"context"
	"fmt"

	"github.com/alibaba/open-code-review/internal/agent"
	"github.com/alibaba/open-code-review/internal/config/toolsconfig"
	"github.com/alibaba/open-code-review/internal/diff"
	"github.com/alibaba/open-code-review/internal/group"
	"github.com/alibaba/open-code-review/internal/llm"
	"github.com/alibaba/open-code-review/internal/mcp"
	"github.com/alibaba/open-code-review/internal/model"
	"github.com/alibaba/open-code-review/internal/stdout"
	"github.com/alibaba/open-code-review/internal/tool"
)

// memberReviewer runs one pinned range through the existing review pipeline.
// The request carries no sibling paths, and this adapter does not add any.
type memberReviewer struct {
	opts groupOptions
}

func (r memberReviewer) Review(ctx context.Context, req group.MemberReviewRequest) (group.MemberReviewResult, error) {
	opts := memberReviewOptions(req, r.opts)
	sessionID, comments, err := runCollectedReview(ctx, opts)
	return group.MemberReviewResult{SessionID: sessionID, Comments: comments}, err
}

func memberReviewOptions(req group.MemberReviewRequest, flags groupOptions) reviewOptions {
	opts := reviewOptions{
		rulePath:              flags.rulePath,
		repoDir:               req.Member.Repo,
		background:            req.Background,
		provider:              flags.provider,
		model:                 flags.model,
		concurrency:           flags.concurrency,
		concurrentTaskTimeout: flags.concurrentTimeout,
		maxTools:              flags.maxTools,
		maxGitProcs:           flags.maxGitProcs,
		maxTokens:             flags.maxTokens,
		maxTokensBudget:       flags.maxTokensBudget,
		effort:                flags.effort,
		excludes:              flags.excludes,
		outputFormat:          "json",
		audience:              "agent",
		resume:                req.Member.ResumeSession,
	}
	if req.Member.BaseIsEmpty {
		opts.commit = req.Member.HeadSHA
	} else {
		opts.from = req.Member.BaseSHA
		opts.to = req.Member.HeadSHA
	}
	return opts
}

// runCollectedReview is the member half of a group run. It uses the same
// agent a direct ocr review would, and it does not emit that review's result.
func runCollectedReview(ctx context.Context, opts reviewOptions) (string, []model.LlmComment, error) {
	contentRef := opts.to
	if contentRef == "" {
		contentRef = opts.commit
	}
	cc, err := loadCommonContext(opts.repoDir, opts.rulePath, contentRef, 0, opts.maxGitProcs, true)
	if err != nil {
		return "", nil, err
	}
	cc.Template.MaxToolRequestTimes = resolveReviewMaxTools(cc.Template.MaxToolRequestTimes, opts.maxTools)
	applyCLIExcludes(cc, splitPaths(opts.excludes))
	if err := validateReviewRefs(cc.RepoDir, opts); err != nil {
		return "", nil, err
	}
	mainToolDefs, err := loadToolDefs(cc.Template.MainTask.Tools)
	if err != nil {
		return "", nil, fmt.Errorf("MAIN_TASK.tools: %w", err)
	}
	var planToolDefs []llm.ToolDef
	if plan := cc.Template.PlanTask; plan != nil {
		planToolDefs, err = loadToolDefs(plan.ToolReferences)
		if err != nil {
			return "", nil, fmt.Errorf("PLAN_TASK.tool_references: %w", err)
		}
	}
	rt, err := loadLLMRuntime(cc.Template, llm.ResolveOptions{
		Provider: opts.provider,
		Model:    opts.model,
		Context:  ctx,
	})
	if err != nil {
		return "", nil, err
	}
	maxTokens, err := resolveMaxTokens(cc.Template.MaxTokens, rt.AppCfg, opts.maxTokens)
	if err != nil {
		return "", nil, err
	}
	cc.Template.MaxTokens = maxTokens
	effort, err := resolveEffort(rt.AppCfg, opts.effort)
	if err != nil {
		return "", nil, err
	}
	cc.Template.ApplyEffort(effort)

	resumeState, err := loadReviewResumeState(cc.RepoDir, opts)
	if err != nil {
		return "", nil, err
	}
	sealed, err := validateResumeIdentity(ctx, cc, opts, rt, resumeState)
	if err != nil {
		return "", nil, err
	}
	var sealedInput *diff.InputResolution
	if sealed != nil {
		sealedInput = &sealed.Resolution
	}
	codeTools, err := prepareReviewCodeTools(ctx, cc.RepoDir, opts, cc.GitRunner, sealedInput)
	if err != nil {
		return "", nil, fmt.Errorf("prepare code tools: %w", err)
	}
	if codeTools.access != nil {
		withSides := toolsconfig.WithComparisonSides
		if codeTools.reader.Mode == tool.ModeWorkspace {
			withSides = toolsconfig.WithWorkspaceSides
		}
		mainToolDefs, err = withSides(mainToolDefs)
		if err != nil {
			return "", nil, err
		}
		planToolDefs, err = withSides(planToolDefs)
		if err != nil {
			return "", nil, err
		}
	}
	tools := buildToolRegistryWithCodeAccess(rt.Collector, codeTools.reader, codeTools.access)
	mcpClients := initMCPClients(ctx, rt.AppCfg, tools, cc.RepoDir, Version)
	defer closeReviewMCPClients(mcpClients)
	mcpToolDefs := mcp.CollectToolDefs(mcpClients, tools)
	planToolDefs = append(planToolDefs, mcpToolDefs...)
	mainToolDefs = append(mainToolDefs, mcpToolDefs...)

	ag := agent.New(agent.Args{
		RepoDir:               cc.RepoDir,
		From:                  opts.from,
		To:                    opts.to,
		Commit:                opts.commit,
		ReviewMode:            reviewModeFromOptions(opts),
		Template:              *cc.Template,
		SystemRule:            cc.Resolver,
		FileFilter:            cc.FileFilter,
		LLMClient:             rt.Client,
		RetryCollector:        rt.RetryCollector,
		Tools:                 tools,
		PlanToolDefs:          planToolDefs,
		MainToolDefs:          mainToolDefs,
		CommentCollector:      rt.Collector,
		CommentWorkerPool:     agent.NewCommentWorkerPool(opts.concurrency),
		MaxConcurrency:        opts.concurrency,
		ConcurrentTaskTimeout: opts.concurrentTaskTimeout,
		Model:                 rt.Model,
		Provider:              rt.Provider,
		EndpointSource:        rt.Source,
		Background:            opts.background,
		GitRunner:             cc.GitRunner,
		Resume:                resumeState,
		SealedInput:           codeTools.resolution,
		MaxTokensBudget:       int64(opts.maxTokensBudget),
		RuntimeConfig:         rt.RuntimeConfig,
	})
	closeRaw := bindRawWriter(rt.RawHolder, cc.RepoDir, ag.Session())
	defer closeRaw()

	restore := stdout.Quiet()
	comments, runErr := ag.Run(ctx)
	restore()
	if err := reviewResultError(runErr, ag.RunManifest()); err != nil {
		return ag.SessionID(), comments, err
	}
	return ag.SessionID(), comments, nil
}

# S71 findings
- S69-pipeline-orchestrator.md:159-185 PipelineDependencies (17 fields), PipelineSettings{ProjectDirectory abs}, NewPipelineService (no error); :270-272 newNewCommand/newResumeCommand/newResearchCommand(pipelineService); :280-282 command rows; :376-378 T24–T26; :380-386 wiring for S71.
- S70-ab-paired-runner.md:271-282 BenchABDependencies, NewBenchABService (no error); :369 NewABResultRepository(projectFileStore); :380 newBenchABCommand (child of bench); :385 command row; :508 T31; :514 wiring.
- S68-wire-wave-8.md §4.1/§4.3: App.FixLoopService, BenchRunnerService, BenchScorecardService; benchCommand variable; addWaveEightServices; newApplication (candidate Apps also run addWaveNineServices).
- S36-wire-wave-4.md:46 D05 / :139 NewTextExtractor(nil) until S69; :316 S31 T34–T35, S30 T25–T26 → S69.
- S31-quote-verifier.md:29 R07 nil client → Go extractor; :133 NewTextExtractor(sidecar.Client); :447-448 T34/T35.
- S30-research-facets.md:425-426 T25/T26.
- S07-core-adapter-contract.md:27 R06 scripted match + max_uses; :35 failure entry → ErrCoreUpstream; no delay field.
- S09-sidecar-protocol-go-client.md:158 sidecar.Start(ctx, spec, handlers) starts at once (not lazy).

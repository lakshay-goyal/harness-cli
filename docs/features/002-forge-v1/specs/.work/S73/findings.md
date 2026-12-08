# S73 findings
- S72-headless-exec.md:229-249 ExecInputOpener/NewExecInputOpener, ExecDependencies (8 fields), NewExecService (no error); :281 newExecCommand; :285 command row (--json required, --answers, --persona, --output-schema, --stop-after); :374-375 T25/T26; :380 wiring.
- S20-wire-wave-2.md:38 D05, :92-94 scannerEventRedactor{scanner} bridges S13 to S07 EventRedactor.
- S59-forgebench-tasks-personas.md:398 T22 → S72/S73.
- S71-wire-wave-9.md §4.1 App.PipelineService; §4.3 waveNinePipelineScript, writeAllGatesApprovedAnswers; §8 hand-over to S73.
- S68-wire-wave-8.md §4.4 scriptedWaveEightEnvironment (adds FORGE_DEPLOYER=fake); §4.1 deploy wrapper.
- S53-wire-wave-6.md:35 R16 Node-less skip reason `node >= 22.18 not available`; :232 helper skips without Node.
- S51 §4.8 commands deploy/undeploy/runs start/logs; S55 newMonitorCommand (S61); S50 newReportCommand (S53).
- S01-foundation-docs-adrs.md:222 Q01 docs/README.md row → closeout or docs pass.
- CROSS-SPEC.md R1: 06-contracts ValidateSpec row → closeout/RFC; S08 note two decode-error patterns → closeout picks one.

# S85 findings (facts used)
- S20 addLintService builds NewSpecLintService early (S20-wire-wave-2.md:104-109); design (S45:130) and verify (S61:124) copy application.SpecLintService, so the lint swap must happen in addLintService itself.
- S61 R04 gives S41 NewEventLogTrajectorySource(eventRepository, SpecService) (S61-wire-wave-7.md:24).
- S68 addWaveEightServices builds UpdateService (addUpdateService) then wraps DeployService with the S65 claim check (S68-wire-wave-8.md:123-143). S77 R31 makes a nil LiveProbeService a build error, so the probe service must exist before wave 8.
- S71 addPipelineService builds PipelineDependencies inline (S71-wire-wave-9.md:78-90); S73 builds ExecService in addWaveTenServices (S73-wire-wave-10-closeout.md:79-92).
- S53 builds the report renderer (S53-wire-wave-6.md:127) and registers newDeployCommand/newRunsCommand/newApproveCommand/newRejectCommand (:216-222). S45 registers newDesignCommand/newDiffCommand (S45-wire-wave-5.md:186-187). S61 registers newMonitorCommand (S61-wire-wave-7.md:245).
- Config has ForgeDirectory only today (internal/config/config.go:31); ProjectDirectory arrives with S11/S28; App.AbsoluteProjectDirectory is S28 D11.
- Constructors checked by grep in each owning spec section 4: S74:137,154,222; S75:184,197,223,227,280; S76:396,422,439; S77:323,355,363,408,412; S78:112,198,242; S79:229,246,304; S80:169,190,204,271; S81:131,164,175,179,215,217; S84:94.

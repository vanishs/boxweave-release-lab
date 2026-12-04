# P0 source selector index (baseline 2d2def5; Incus SDK 7.7.0)

Mechanical selector-name matches in actual Go files, for navigation, not a type-resolved runtime call graph. Includes same-name false positives and conditional branches. The reviewed tool matrix is the semantic mapping.

## internal/native/archive_children.go

- `archiveCapability`: GetProject:34
- `readArchiveChild`: GetInstanceSnapshot:74, GetInstanceBackup:86
- `archiveChildAbsent`: GetInstanceSnapshot:110, GetInstanceBackup:112
- `ApplyArchiveChild`: CreateInstanceSnapshot:150, CreateInstanceBackup:156, DeleteInstanceSnapshot:167, DeleteInstanceBackup:169, HasExtension:172, UpdateInstance:178
- `ExportArchiveBackup`: GetInstanceBackupFile:239

## internal/native/backup_image.go

- `PublishPortableRootImage`: GetImages:402, CreateImage:418

## internal/native/box.go

- `confined`: ConnectIncusUnixWithContext:108, UseProject:114
- `confinedExactBox`: GetInstance:129
- `CheckBootstrap`: GetProfile:230
- `create`: HasExtension:352, GetProject:355, GetInstance:383, GetProfile:405, CreateInstance:443, Get:452
- `NativeOperation`: GetOperation:467
- `OriginalOperationInactive`: GetOperations:488
- `SetPower`: GetInstance:552, UpdateInstanceState:566, Get:570
- `UpdateBox`: GetInstance:584, GetProject:611, GetProject:625, UpdateInstance:683, Get:687
- `DeleteBox`: GetInstance:704, DeleteInstance:719, Get:723
- `Exec`: ExecInstance:770, Get:777
- `ReadRecordedOutput`: GetConnectionInfo:910, DoHTTP:922
- `observeCreated`: GetInstance:980
- `ConfirmDeleteAbsence`: GetInstance:1015

## internal/native/box_detail.go

- `readExactBoxFull`: HasExtension:39, GetInstanceFull:42

## internal/native/box_logs.go

- `verifyLogIdentity`: GetInstance:92
- `readExactBoxLog`: GetInstanceLogfiles:118, HasExtension:137, GetInstanceConsoleLog:140, GetInstanceLogfile:142

## internal/native/create_recovery.go

- `ObserveCreateRecoveryIdle`: GetOperations:17

## internal/native/environment_images.go

- `privateImageProject`: GetProject:42
- `resolveOwnedImage`: GetImage:59
- `publishExactArchiveImage`: GetImages:99, GetInstance:108, CreateImage:124
- `environmentNativeID`: Get:138
- `DeleteExactOwnedImage`: DeleteImage:190
- `VerifyOwnedImageAbsent`: GetImage:217
- `resolvePinnedImage`: GetImage:280
- `RebuildExactBoxFromImage`: HasExtension:356, GetInstanceSnapshotNames:365, GetInstance:382, RebuildInstance:390
- `ListLocalImageCatalog`: GetImageAliases:443, GetImages:447

## internal/native/exec_gc.go

- `DeleteExactRecordedOutput`: GetConnectionInfo:31, DoHTTP:43

## internal/native/exec_quota.go

- `preflightExecSpoolHeadroom`: GetStoragePoolVolumeState:53

## internal/native/file.go

- `inspectGuestComponents`: Lstat:112
- `ReadGuestFile`: Open:327, Lstat:340
- `CreateGuestFile`: OpenFile:393, Open:411

## internal/native/file_connection.go

- `openBoundedGuestFileConn`: GetConnectionInfo:17, GetHTTPClient:24, GetInstanceFileSFTPConn:35

## internal/native/file_directory.go

- `readGuestDirectory`: ReadDirContext:77

## internal/native/file_observation.go

- `DigestGuestFile`: Open:85, Lstat:97

## internal/native/file_state.go

- `observeGuestFileSessionState`: GetServer:91, GetStoragePool:95

## internal/native/file_transfer_copy.go

- `CopyGuestFile`: Open:30, Stat:35, Stat:49
- `publishGuestObserved`: OpenFile:88, Open:104

## internal/native/file_workflows.go

- `VisitGuestLines`: Open:33, Lstat:81
- `MkdirGuestFile`: Mkdir:116

## internal/native/forward.go

- `UpdateOwnedForward`: GetProject:134, GetInstance:144, UpdateInstance:166, Get:170, Get:173
- `ObserveOwnedForward`: GetInstance:186

## internal/native/image_source.go

- `localImageSource`: GetImageAlias:47, GetImage:57

## internal/native/network_project_scan.go

- `scanNativeProject`: GetInstanceNames:60, GetInstances:64, GetNetwork:132, GetNetworkLeases:136, GetNetworkState:142, GetInstanceNames:168, GetInstances:179, GetNetwork:216, GetNetworkState:224, GetNetworkLeases:235

## internal/native/observation.go

- `ObserveOwnedBox`: ConnectIncusUnixWithContext:34, UseProject:38, GetInstance:39

## internal/native/peer_acl_isolation.go

- `names`: GetInstanceNames:35
- `get`: GetInstance:36
- `disableAutostart`: UpdateInstance:38, Get:42, Get:45
- `stop`: UpdateInstanceState:48, Get:52, Get:55
- `terminal`: GetOperation:58
- `IsolateSharedPeerACLWithClient`: UseProject:296

## internal/native/peer_static_binding.go

- `ObserveOriginalCreateStaticPeerBinding`: HasExtension:104, GetNetwork:108, GetProject:115, GetNetworkLeases:122, GetInstance:134, GetNetwork:138, GetProject:142, GetNetworkLeases:146
- `readCreatePeerInventory`: HasExtension:180, GetNetwork:183, GetNetworkLeases:194, GetInstanceNames:219, GetInstances:226
- `ReadCreateAddressCapacity`: GetProject:350, GetProfile:354
- `peerLivePrefixes`: GetNetworkState:384

## internal/native/readiness.go

- `DispatchReadinessProbe`: ExecInstance:108, Get:115

## internal/native/status.go

- `Read`: ConnectIncusUnixWithContext:103, GetProjectNames:108, UseProject:118, GetProject:119, GetServer:135, GetProfile:155, GetStoragePool:178

## internal/native/storage_filesystem.go

- `inspectDirPoolFilesystem`: Lstat:34, Stat:38

## internal/native/storage_quota_witness.go

- `secureRootOwnedRegular`: Lstat:62
- `recentHostQuotaWitness`: Stat:88

## internal/native/volumes.go

- `volumeNamespace`: GetProject:50
- `VolumePool`: GetProfile:68, GetStoragePool:74
- `exactVolume`: GetStoragePoolVolume:93
- `volumeAttachmentMatches`: Get:131, Get:131, GetInstance:134
- `ObserveVolume`: HasExtension:168, GetStoragePoolVolumeState:169
- `volumeMustBeAbsent`: GetStoragePoolVolume:179
- `CreateVolume`: CreateStoragePoolVolume:203
- `CopyVolume`: CopyStoragePoolVolume:236, GetTarget:243
- `ResizeVolume`: UpdateStoragePoolVolume:298
- `DeleteVolume`: GetStoragePoolVolumeSnapshotNames:324, DeleteStoragePoolVolume:331
- `ChangeVolumeAttachment`: UpdateInstance:425

## internal/install/dependency.go

- `nativePlan`: Lstat:74, Lstat:83
- `NativeDependencyBootstrap`: Lstat:195

## internal/install/diagnostic_observe.go

- `diagnosticReadFile`: Lstat:60
- `diagnosticJournal`: Lstat:113
- `diagnosticScopedArtifacts`: Lstat:129
- `ObserveDiagnosticInstallation`: Lstat:267

## internal/install/forward_upgrade_apply.go

- `forwardRemoveStage`: Lstat:148

## internal/install/forward_upgrade_gate.go

- `CheckForwardFence`: Lstat:18

## internal/install/forward_upgrade_witness.go

- `forwardNative`: UseProject:135, UseProject:164, GetInstanceState:164
- `forwardFiles`: Lstat:237

## internal/install/health.go

- `observeInstalledRetirement`: Lstat:137

## internal/install/local.go

- `ReadManifest`: Lstat:142
- `Status`: Lstat:170
- `Stage`: Lstat:269, Lstat:278, Lstat:297
- `verifyInstalledRetirementUnit`: Lstat:366
- `verifyRetirementNativePrepared`: Lstat:395

## internal/install/maintenance_observe.go

- `maintenanceDirectory`: Lstat:141
- `ObserveMaintenanceNative`: UseProject:400, UseProject:401, GetInstanceNames:404, GetInstances:408, GetOperations:441, GetProjectNames:454, GetProject:459, GetProfile:463, GetNetwork:474, GetNetworkACLNames:493, GetNetworkACL:498, GetNetworkACL:543

## internal/install/native_fresh_ipv4.go

- `inspectScopedIPv4`: GetProjectNames:146, GetInstancesAllProjects:154, GetProject:159, UseProject:163, GetProfile:163, GetNetwork:167, GetNetworkLeases:191, GetNetworkForwardAddresses:195, GetNetworksAllProjects:199
- `provisionFreshIPv4`: Lstat:261, UpdateNetwork:297

## internal/install/native_migration_apply.go

- `NativeMigrationApply`: Lstat:92
- `verifyMigratedNative`: Lstat:177

## internal/install/native_migration_journal.go

- `migrationDirSafe`: Lstat:37
- `readMigrationJournal`: Lstat:68
- `shaNative`: Lstat:155

## internal/install/native_migration_plan.go

- `NativeMigrationReview`: Lstat:162, Lstat:187

## internal/install/native_migration_recovery.go

- `NativeMigrationRollback`: Lstat:76
- `NativeMigrationFinalize`: Lstat:134

## internal/install/native_peer_root_grant_apply.go

- `nativePeerRootGrantApplyWithContentionFault`: ConnectIncusUnixWithContext:74, GetNetworkACL:105, GetNetwork:110, UpdateNetworkACL:127, GetNetworkACL:130, GetNetworkACL:171
- `nativePeerRootContainFailedTarget`: ConnectIncusUnixWithContext:218, UseProject:222, GetInstance:225, UpdateInstanceState:237
- `nativePeerRootResumeGrantVerified`: UseProject:263, ConnectIncusUnixWithContext:273, UseProject:274, UpdateInstanceState:277, UpdateInstanceState:287, GetInstance:302

## internal/install/native_peer_root_grant_recovery.go

- `NativePeerRootReconcileCompletedUnknownGrant`: ConnectIncusUnixWithContext:44, GetNetwork:61, GetNetworkACL:69, UseProject:73, GetInstance:76

## internal/install/native_peer_root_grant_review.go

- `nativePeerRootGrantReview`: ConnectIncusUnixWithContext:47, GetNetwork:68, GetNetworkACL:72, UseProject:102, GetInstance:106

## internal/install/native_peer_root_integrated.go

- `nativePeerIntegratedReview`: ConnectIncusUnixWithContext:55, GetNetwork:76, GetNetworkACL:80, UseProject:125, GetInstance:129
- `nativePeerRootStartVerifiedWithSnapshot`: UseProject:265, ConnectIncusUnixWithContext:279, UseProject:280, UpdateInstanceState:283, UpdateInstanceState:293, GetInstance:308
- `nativePeerRootIntegratedApplyWithCompletionFault`: ConnectIncusUnixWithContext:385, GetNetwork:413, GetNetworkACL:431, UpdateNetworkACL:439, GetNetworkACL:442, GetNetworkACL:486

## internal/install/native_peer_root_recovery.go

- `NativePeerRootReconcileCompletedUnknown`: ConnectIncusUnixWithContext:55, GetNetwork:75, GetNetworkACL:105, UseProject:112, GetInstance:115

## internal/install/native_peer_root_socket.go

- `nativePeerRootReclaimStaleSocket`: Lstat:129, Lstat:149

## internal/install/native_prepare_retirement_check.go

- `NativePrepareRetirementCheck`: Lstat:52, UseProject:80, GetProject:82, GetProfile:86, GetNetworkACLNames:90, GetNetworkACL:96, Lstat:112

## internal/install/native_prereq.go

- `NativePrerequisites`: ConnectIncusUnixWithContext:231, GetServer:236, UseProject:254, GetProject:255, GetProfile:272, GetStoragePool:290, GetNetwork:312, GetNetworkACL:317

## internal/install/native_prereq_prepare.go

- `nativePrepareSave`: Lstat:69
- `NativePrepareStatus`: Lstat:96
- `NativePrepareRollback`: UseProject:152, GetInstanceNames:153, GetProfile:157, GetProject:161, GetNetworkACL:174, UpdateProfile:184, UpdateProject:189, GetNetworkACL:194, DeleteNetworkACL:201, GetProfile:206, GetProject:210, GetNetworkACLNames:214
- `NativePrepareArchive`: UseProject:252, GetInstanceNames:253, GetProject:257, GetProfile:261, GetNetworkACLNames:265

## internal/install/native_scope_common.go

- `prepareClient`: ConnectIncusUnixWithContext:227

## internal/install/native_scoped_inventory.go

- `nativeScopedInstances`: GetInstancesAllProjects:104, UseProject:112, GetInstanceNames:112

## internal/install/native_scriptlet_apply.go

- `nativeScriptletSaveJournal`: Lstat:111, OpenFile:116
- `nativeScriptletLoadJournal`: Lstat:161
- `NativeScriptletApply`: ConnectIncusUnixWithContext:205
- `nativeScriptletApplyWithClient`: Lstat:217, GetServer:231, GetCertificates:235, GetNetworkACL:239, UseProject:243, GetProject:243, UpdateServer:269, GetServer:272
- `NativeScriptletRollback`: ConnectIncusUnixWithContext:299
- `nativeScriptletRollbackWithClient`: GetServer:323, UpdateServer:343, GetServer:346
- `NativeScriptletReconcile`: ConnectIncusUnixWithContext:377
- `nativeScriptletReconcileWithClient`: GetServer:399, GetServer:403

## internal/install/native_scriptlet_plan.go

- `NativeScriptletPlanReview`: ConnectIncusUnixWithContext:150
- `nativeScriptletInspectWithClient`: GetServer:165, GetCertificates:169, GetNetworkACL:173, UseProject:177, GetProject:177, GetServer:187, GetCertificates:191, GetNetworkACL:195, UseProject:199, GetProject:199

## internal/install/network_peer_conntrack_journal.go

- `nativePeerConntrackWriteIntent`: Lstat:61
- `nativePeerConntrackLoadJournal`: Lstat:98

## internal/install/network_peer_conntrack_legacy.go

- `NativePeerConntrackPurge`: ConnectIncusUnixWithContext:150
- `nativePeerConntrackWithClient`: GetNetworkACL:199
- `nativePeerConntrackAllStopped`: UseProject:241, GetInstance:246

## internal/install/network_peer_conntrack_operation.go

- `nativePeerConntrackPrepareOriginalJournalDirectory`: Lstat:36, Lstat:44

## internal/install/network_peer_conntrack_review.go

- `nativePeerConntrackReviewWithClient`: GetNetworkACL:110
- `NativePeerConntrackReview`: ConnectIncusUnixWithContext:157

## internal/install/network_peer_conntrack_store.go

- `NativePeerConntrackPurgeFromStore`: ConnectIncusUnixWithContext:104

## internal/install/network_peer_fresh_ipv6.go

- `nativePeerFreshIPv6Snapshot`: GetNetworksAllProjects:81

## internal/install/network_peer_fresh_quarantine.go

- `nativePeerFreshQuarantineRead`: UseProject:36, GetNetwork:37, GetProject:45, GetProfile:49, GetNetworkACL:61
- `nativePeerFreshQuarantineSetup`: UseProject:102, UseProject:103, GetProfile:104, GetProject:108, GetNetwork:112, GetNetworkACL:120, CreateNetworkACL:148, UpdateProject:151, UpdateProfile:154

## internal/install/network_peer_fresh_sdk.go

- `nativePeerFreshSDKSnapshot`: UseProject:21, GetServer:22, GetNetworkACLNames:40, GetNetwork:55, GetProject:59, UseProject:64, GetProfile:64, GetStoragePool:73
- `nativePeerFreshRootSnapshot`: UseProject:118, GetProfile:118

## internal/install/network_peer_global_overlap.go

- `nativePeerGlobalNetworkScopeSnapshot`: GetNetworksAllProjects:29, GetInstancesAllProjects:33

## internal/install/network_peer_guard_journal.go

- `nativePeerGuardJournalPrepareAt`: Lstat:108
- `nativePeerGuardJournalLoadAt`: Lstat:169

## internal/install/network_peer_root_audit.go

- `NativePeerBridgeAudit`: ConnectIncusUnixWithContext:49
- `nativePeerBridgeAuditScoped`: GetNetwork:83, UseProject:96, GetProject:97, GetProfile:106, GetNetworkACL:125, GetInstanceNames:135, GetInstance:144, GetNetwork:155, GetNetworkACL:159, GetProject:163, GetProfile:167

## internal/install/network_peer_scoped_acl_cas.go

- `getACL`: UseProject:22, GetNetworkACL:22
- `casACL`: UseProject:25, UpdateNetworkACL:25

## internal/install/network_peer_scoped_apply.go

- `nativeScopedPeerApply`: UseProject:38

## internal/install/network_peer_scoped_create.go

- `nativeScopedCreateOriginalInactive`: GetOperation:33, GetOperations:41
- `nativeScopedCreateLeaseCheck`: GetNetworkLeases:89, GetInstancesAllProjects:113
- `nativeScopedLifecycleInventory`: UseProject:204, GetInstance:213, GetNetworkACL:227, GetNetworkACLNames:233
- `nativeScopedCreateReview`: UseProject:271, GetInstance:275, GetNetworkACL:291
- `nativeScopedCreateAttached`: UseProject:309, GetInstance:309, GetNetworkACL:316
- `nativeScopedCreateApply`: UseProject:345, CreateNetworkACL:372, GetNetworkACL:375, UseProject:379, GetInstance:380, UpdateInstance:386, UpdateInstance:417

## internal/install/network_peer_scoped_degraded_boot.go

- `CheckScopedGuardDegraded`: Lstat:19
- `scopedGuardColdBootEligible`: Lstat:31

## internal/install/network_peer_scoped_delete.go

- `nativeScopedDeleteReview`: UseProject:66, GetInstance:70, GetNetworkACL:88
- `nativeScopedDeleteApply`: UseProject:111, DeleteNetworkACL:137, GetNetworkACL:141, UseProject:144, GetInstance:144

## internal/install/network_peer_scoped_install.go

- `scopedWriteExclusive`: Lstat:130, OpenFile:144
- `CheckScopedServeMode`: Lstat:182
- `verifyScopedInstalled`: Lstat:235

## internal/install/network_peer_scoped_lifecycle_recovery.go

- `nativeScopedLifecycleRecover`: UseProject:43, UseProject:44, GetInstance:78, GetNetworkACL:81
- `nativeScopedRecoveryIdle`: GetOperations:114
- `nativeScopedCompletedCreateRead`: UseProject:127, GetInstance:127, GetNetworkACL:138
- `nativeScopedCompletedCreateLeaseCheck`: UseProject:156

## internal/install/network_peer_scoped_lifecycle_socket.go

- `NativeScopedLifecycleServe`: Lstat:93, Lstat:100

## internal/install/network_peer_scoped_offline.go

- `scopedOfflineNativeTargets`: GetNetworkACLNames:127, GetNetworkACL:167
- `scopedOfflineTarget`: UseProject:205, GetNetworkACL:212
- `scopedOfflineReviewRead`: UseProject:259, UseProject:274, GetOperations:274

## internal/install/network_peer_scoped_offline_archive.go

- `scopedOfflineArchiveBinding`: Lstat:114
- `scopedOfflineReceiptWrite`: OpenFile:179
- `NativeScopedOfflineArchiveStep`: UseProject:354, UseProject:357, GetInstance:358, DeleteInstance:362, GetNetworkACL:373, DeleteNetworkACL:377

## internal/install/network_peer_scoped_provenance.go

- `nativeScopedPeerGlobal`: UseProject:86, GetNetworkACLNames:103, GetNetworkACL:125

## internal/install/network_peer_scoped_recover.go

- `nativeScopedPeerRecover`: UseProject:95

## internal/install/network_peer_scoped_retirement.go

- `refuseScopedRetirementInProgress`: Lstat:30, Lstat:33
- `scopedRetirementDetached`: Lstat:73
- `scopedRetirementFenceMatches`: Lstat:95, Lstat:111, Lstat:128
- `scopedRetirementNativeReadMode`: UseProject:293, UseProject:294, GetInstanceNames:295, GetOperations:299, GetNetwork:308, GetProject:320, GetProfile:324, GetNetworkACL:334, GetNetworkACLNames:349
- `nativeScopedRetirementApplyMode`: UseProject:515, UseProject:516, UpdateProfile:519, UpdateProject:521, DeleteNetworkACL:523

## internal/install/network_peer_scoped_root_sdk_collector.go

- `network`: UseProject:29, GetNetwork:29
- `names`: UseProject:32, GetInstanceNames:32
- `instance`: UseProject:35, GetInstance:35
- `acl`: UseProject:38, GetNetworkACL:38

## internal/install/network_peer_state_audit.go

- `NativePeerBridgeAuditFromStore`: ConnectIncusUnixWithContext:40

## internal/install/scoped_drain_fence.go

- `CheckScopedDrainFence`: Lstat:15
- `CheckOfflineRetirementFence`: Lstat:48

## internal/install/scoped_retirement_lxc.go

- `VerifyScopedRetirementPolicy`: Lstat:69

## internal/control/exec_archive.go

- `execArchiveDirectory`: Lstat:49
- `captureExecStream`: Lstat:107, Lstat:182

## internal/state/artifact_worker.go

- `executeArtifact`: Lstat:117

## internal/state/diagnostic_snapshot.go

- `diagnosticCopy`: OpenFile:122
- `OpenDiagnosticSnapshot`: Lstat:275

## internal/state/file_transfer_cleanup.go

- `releaseTerminalTransferStage`: Lstat:62

## internal/state/file_transfer_stage.go

- `openPrivateStageDirectory`: Lstat:76
- `createPrivateStage`: OpenFile:118
- `openTransferStage`: Lstat:153, OpenFile:161, Lstat:171

## internal/state/network_audit_read_only.go

- `inspectNetworkAuditIdentity`: Lstat:30, Lstat:34
- `pinNetworkAuditConnector`: OpenFile:65, OpenFile:69

## internal/state/store.go

- `openStore`: Lstat:203, Lstat:210, OpenFile:220

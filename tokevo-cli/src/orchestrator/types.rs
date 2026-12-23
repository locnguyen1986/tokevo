use std::collections::BTreeMap;

use serde::{Deserialize, Serialize};

#[derive(Debug, Clone, Default)]
pub struct ModelProfile {
    pub name: String,
    pub env: BTreeMap<String, String>,
    pub unset_env: Vec<String>,
    pub reset_model_selection: bool,
}

#[derive(Debug, Clone, Default)]
pub struct StepConfig {
    pub template: String,
    pub profile: Option<String>,
    pub can_run_commands: Option<bool>,
    pub can_install_tools: Option<bool>,
    pub tools_to_run: Option<Vec<String>>,
}

#[derive(Debug, Clone)]
pub struct LimitsConfig {
    pub max_duration_hours: Option<f64>,
    pub per_agent_timeout_seconds: u64,
}

#[derive(Debug, Clone)]
pub struct OrchestratorConfig {
    pub worker: StepConfig,
    pub no_validators: bool,
    pub no_planning: bool,
    pub cleanup: Vec<StepConfig>,
    pub profiles: BTreeMap<String, ModelProfile>,
    pub max_retries: u32,
    pub max_context_chars: usize,
    pub limits: LimitsConfig,
    pub work_dir: String,
    pub session_dir: Option<String>,
    pub plan_path: Option<String>,
    pub hooks: BTreeMap<String, Vec<HookEntry>>,
    pub hook_definitions: BTreeMap<String, HookDefinition>,
}

#[derive(Debug, Clone, Default)]
pub struct HookEntry {
    pub command: Option<String>,
    pub hook: Option<String>,
    pub timeout: Option<u64>,
}

#[derive(Debug, Clone)]
pub struct HookDefinition {
    pub command: String,
    pub timeout: Option<u64>,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum RunStatus {
    Success,
    Error,
    Timeout,
}

impl RunStatus {
    pub fn as_str(&self) -> &'static str {
        match self {
            RunStatus::Success => "success",
            RunStatus::Error => "error",
            RunStatus::Timeout => "timeout",
        }
    }
}

#[derive(Debug, Clone, Serialize, Deserialize, PartialEq)]
pub struct FileChange {
    pub file: String,
    pub additions: u64,
    pub deletions: u64,
}

#[derive(Debug, Clone)]
pub struct RunResult {
    pub run_id: u64,
    pub template: String,
    pub profile_name: String,
    pub status: RunStatus,
    pub started_at: String,
    pub finished_at: String,
    pub duration_seconds: f64,
    pub output: String,
    pub error: String,
    pub return_code: i32,
    pub commit_hash: String,
    pub run_dir: Option<String>,
    pub files_changed: Vec<FileChange>,
    pub input_tokens: u64,
    pub output_tokens: u64,
    pub cache_read_tokens: u64,
    pub validator_name: Option<String>,
    pub session_id: String,
    pub attempts: u32,
}

#[derive(Debug, Clone)]
pub struct ValidatorVerdict {
    pub passed: bool,
    pub confidence: String,
    pub reason: String,
    pub issues: Vec<String>,
}

#[derive(Debug, Clone)]
pub struct ShellCheckResult {
    pub name: String,
    pub passed: bool,
    pub output: String,
    pub exit_code: i32,
}

#[derive(Debug, Clone)]
pub struct ValidatorRunOutcome {
    pub template: String,
    pub verdict: Option<ValidatorVerdict>,
}

#[derive(Debug, Clone)]
pub struct GateResult {
    pub passed: bool,
    pub shell_results: Vec<ShellCheckResult>,
    pub validator_results: Vec<ValidatorRunOutcome>,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, Serialize, Deserialize, Default)]
#[serde(rename_all = "snake_case")]
pub enum TaskStatus {
    #[default]
    Pending,
    InProgress,
    Implemented,
    Verified,
    Failed,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, Serialize, Deserialize, Default)]
#[serde(rename_all = "snake_case")]
pub enum PhaseStatus {
    #[default]
    Pending,
    InProgress,
    Completed,
}

#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct TaskItem {
    pub id: String,
    #[serde(default)]
    pub description: String,
    #[serde(default)]
    pub status: TaskStatus,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub guidelines: Option<String>,
    #[serde(default, alias = "acceptanceCriteria", rename = "acceptance_criteria")]
    pub acceptance_criteria: Vec<String>,
    #[serde(default = "default_batch")]
    pub batch: u32,
    #[serde(
        default,
        skip_serializing_if = "Option::is_none",
        rename = "retryCount"
    )]
    pub retry_count: Option<u32>,
    #[serde(
        default,
        skip_serializing_if = "Option::is_none",
        alias = "failReason",
        rename = "fail_reason"
    )]
    pub fail_reason: Option<String>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub fix_for: Option<String>,
}

fn default_batch() -> u32 {
    1
}

#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct Phase {
    pub id: String,
    #[serde(default)]
    pub name: String,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub description: Option<String>,
    #[serde(default)]
    pub status: PhaseStatus,
    #[serde(default)]
    pub tasks: Vec<TaskItem>,
}

#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct ValidatorEntry {
    #[serde(default)]
    pub template: String,
    #[serde(default = "default_validator_frequency")]
    pub frequency: String,
}

fn default_validator_frequency() -> String {
    "end_of_phase".to_string()
}

#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct ShellCheck {
    #[serde(default)]
    pub command: String,
    #[serde(default = "default_shell_frequency")]
    pub frequency: String,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub name: Option<String>,
}

fn default_shell_frequency() -> String {
    "every_batch".to_string()
}

#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct CycleConfig {
    #[serde(default)]
    pub validators: Vec<ValidatorEntry>,
    #[serde(default, alias = "shellChecks", rename = "shell_checks")]
    pub shell_checks: Vec<ShellCheck>,
    #[serde(
        default = "default_commit_format",
        alias = "commitFormat",
        rename = "commit_format"
    )]
    pub commit_format: String,
}

pub fn default_commit_format() -> String {
    "feat(<scope>): <description>".to_string()
}

impl Default for CycleConfig {
    fn default() -> Self {
        CycleConfig {
            validators: Vec::new(),
            shell_checks: Vec::new(),
            commit_format: default_commit_format(),
        }
    }
}

#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct ChecklistData {
    #[serde(default, alias = "projectName", rename = "project_name")]
    pub project_name: String,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub description: Option<String>,
    #[serde(default, alias = "cycleConfig", rename = "cycle_config")]
    pub cycle_config: CycleConfig,
    #[serde(default)]
    pub phases: Vec<Phase>,
}

#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct SessionMeta {
    #[serde(rename = "createdAt")]
    pub created_at: String,
    #[serde(rename = "lastUsedAt")]
    pub last_used_at: String,
    #[serde(rename = "workDir", default)]
    pub work_dir: String,
}

#[derive(Debug, Clone)]
pub struct SessionInfo {
    pub name: String,
    pub path: String,
    pub run_count: usize,
    pub last_run_at: String,
    pub last_used_at: String,
    pub has_plan: bool,
    pub completed: bool,
}

#[derive(Debug, Clone, Default, Serialize, Deserialize)]
pub struct Checkpoint {
    #[serde(rename = "runCounter", default)]
    pub run_counter: u64,
    #[serde(default)]
    pub completed: bool,
    #[serde(rename = "elapsedSeconds", default)]
    pub elapsed_seconds: f64,
    #[serde(rename = "phaseRunIds", default)]
    pub phase_run_ids: BTreeMap<String, Vec<u64>>,
    #[serde(default)]
    pub timestamp: String,
    #[serde(rename = "exitApproved", default, skip_serializing)]
    pub exit_approved: bool,
}

#[derive(Debug, Clone)]
pub struct WorktreeInfo {
    pub path: String,
    pub branch: String,
    pub task_id: String,
}

#[derive(Debug, Clone)]
pub struct MergeOutcome {
    pub success: bool,
    pub conflicts: Vec<String>,
}

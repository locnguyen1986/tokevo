interface UserProfile {
  id: string;
  email?: string;
  username?: string;
  first_name?: string;
  last_name?: string;
  name?: string;
  picture?: string;
  object: string;
  role?: string;
  is_admin?: boolean;
  has_internal_access?: boolean;
  enabled?: boolean;
  active?: boolean;
  created_at?: string;
  updated_at?: string;
  last_login_at?: string;
  groups?: Group[];
  roles?: string[];
}

interface Group {
  id: string;
  name: string;
  path?: string;
  created_at?: string;
  updated_at?: string;
}

interface Provider {
  id: string;
  name: string;
  vendor: string;
  kind?: string;
  base_url?: string;
  endpoints?: Endpoint[];
  active: boolean;
  category?: string;
  model_count?: number;
  model_active_count?: number;
  metadata?: Record<string, unknown>;
  upstream_headers?: Record<string, string>;
  created_at?: string;
  updated_at?: string;
}

interface Endpoint {
  url: string;
  weight?: number;
  priority?: number;
  healthy?: boolean;
}

interface PriceLine {
  unit:
    | "per_1k_prompt_tokens"
    | "per_1k_completion_tokens"
    | "per_1k_cache_creation_tokens"
    | "per_1k_cache_creation_1h_tokens"
    | "per_1k_cache_read_tokens"
    | "per_request"
    | "per_image"
    | "per_web_search"
    | "per_internal_reasoning"
    | "per_1k_audio_input_tokens"
    | "per_1k_audio_cache_read_tokens"
    | "per_1k_audio_output_tokens"
    | "per_1k_image_input_tokens"
    | "per_1k_image_cache_read_tokens"
    | "per_1k_audio_input_seconds";
  amount_micro_usd: number;
  currency: string;
}

interface ModelAlias {
  model_public_id: string;
  alias: string;
  created_at: string;
  updated_at: string;
  shadowed?: boolean;
}

interface ProviderModel {
  id: string;
  offering_id?: number;
  provider_id: string;
  provider_vendor: string;
  model_catalog_id?: string;
  model_public_id: string;
  provider_original_model_id: string;
  model_display_name: string;
  category: string;
  category_order_number?: number;
  model_order_number?: number;
  pricing: {
    lines?: PriceLine[];
  };
  pricing_source?: "synced" | "manual";
  token_limits?: {
    context_length?: number;
    max_completion_tokens?: number;
  };
  family?: string;
  active: boolean;
  supports_audio?: boolean;
  supports_embeddings?: boolean;
  supports_images?: boolean;
  supports_reasoning?: boolean;
  supports_instruct?: boolean;
  supports_video?: boolean;
  supports_tools?: boolean;
  supports_browser?: boolean;
  created_at?: number;
  updated_at?: number;
}

interface ProviderModelPreview {
  model_public_id: string;
  provider_original_model_id: string;
  model_display_name: string;
  category: string;
  category_order_number?: number;
  model_order_number?: number;
  pricing: ProviderModel["pricing"];
  token_limits?: ProviderModel["token_limits"];
  family?: string;
  supports_audio?: boolean;
  supports_embeddings?: boolean;
  supports_images?: boolean;
  supports_reasoning?: boolean;
  supports_instruct?: boolean;
  supports_video?: boolean;
  supports_tools?: boolean;
  supports_browser?: boolean;
  already_synced: boolean;
  active: boolean;
  provider_model_public_id?: string;
}

interface ModelCatalog {
  id: string;
  public_id: string;
  model_display_name?: string;
  description?: string;
  supported_parameters?: unknown;
  architecture?:
    | string
    | {
        modality?: string;
        input_modalities?: string[] | null;
        output_modalities?: string[] | null;
        tokenizer?: string;
        instruct_type?: string | null;
      };
  tags?: string[];
  notes?: string;
  context_length?: number;
  is_moderated?: boolean;
  active?: boolean;
  extras?: Record<string, unknown>;
  status?: string;
  family?: string;
  experimental?: boolean;
  supports_images?: boolean;
  supports_embeddings?: boolean;
  supports_reasoning?: boolean;
  supports_instruct?: boolean;
  supports_audio?: boolean;
  supports_video?: boolean;
  supports_tools?: boolean;
  supports_browser?: boolean;
  last_synced_at?: number;
  created_at?: number;
  updated_at?: number;
}

interface ListResponse<T> {
  data: T[];
  total?: number;
  limit?: number;
  offset?: number;
}

interface OrganizationMember {
  id: string;
  internal_id: number;
  organization_id: number;
  user_id: number;
  role: "admin" | "member";
  is_owner?: boolean;
  email?: string;
  name?: string;
  joined_at: string;
  created_at: string;
  updated_at: string;
}

interface SyncProviderResponse {
  synced_models_count: number;
  discovered_models_count?: number;
  selected_models_count?: number;
  message?: string;
}

interface UsagePeriod {
  start_date: string;
  end_date: string;
}

interface AdminUsageSummary {
  model: string;
  provider: string;
  total_prompt_tokens: number;
  total_completion_tokens: number;
  total_tokens: number;
  request_count: number;
  estimated_cost_usd?: string;
  cache_read_tokens?: number;
  cache_creation_tokens?: number;
  source?: string;
  user_agent?: string;
  client_name?: string;
}

interface UserDailyUsageDetail {
  date: string;
  total_tokens: number;
  request_count: number;
}

interface UserHourlyUsageDetail {
  hour: number;
  total_tokens: number;
  request_count: number;
}

interface UserUsageDetail {
  user_id: string;
  email?: string;
  username?: string;
  name?: string;
  principal_kind?: "agent";
  total_prompt_tokens: number;
  total_completion_tokens: number;
  total_tokens: number;
  request_count: number;
  estimated_cost_usd?: string;
  by_model?: AdminUsageSummary[];
  by_provider?: AdminUsageSummary[];
  daily_usage?: UserDailyUsageDetail[];
  hourly_usage?: UserHourlyUsageDetail[];
}

interface AllUsersUsageResponse {
  period: UsagePeriod;
  users: UserUsageDetail[];
  total: number;
}

interface PlatformUsageResponse {
  period: UsagePeriod;
  total_usage: AdminUsageSummary;
  by_model: AdminUsageSummary[];
  by_provider: AdminUsageSummary[];
  top_users: UserUsage[];
  owner_cost_usd?: string;
}

interface UserUsage {
  user_id: string;
  email?: string;
  total_prompt_tokens: number;
  total_completion_tokens: number;
  total_tokens: number;
  request_count: number;
  estimated_cost_usd?: string;
}

interface PlatformDailyTrend {
  date: string;
  total_prompt_tokens: number;
  total_completion_tokens: number;
  total_tokens: number;
  request_count: number;
  active_users: number;
  estimated_cost_usd: string;
}

interface AdminConfigEntry {
  id: number;
  config_key: string;
  config_value: string;
  env_value: string;
  source: "env" | "admin";
  is_sensitive: boolean;
  category: string;
  description: string;
  updated_by?: string;
  created_at: string;
  updated_at: string;
  status?: "synced" | "missing" | "overridden" | "reported" | "mixed" | "unobserved";
  service: string;
  runtime_name: string;
  value_type: "string" | "int" | "float" | "bool" | "duration";
  options?: string[];
  default_value: string;
  applied_value: string;
  reload_class?: "hot" | "restart";
  editable: boolean;
  pending_restart: boolean;
}

type CatalogLifecycle = "draft" | "live" | "retired";

interface CatalogPricing {
  lines: PriceLine[] | null;
}

interface CatalogTokenLimits {
  context_length: number;
  max_completion_tokens: number;
}

interface CatalogModel {
  id: number;
  public_id: string;
  display_name: string;
  family: string;
  description: string | null;
  context_length: number | null;
  max_completion_tokens: number | null;
  supports_images: boolean;
  supports_embeddings: boolean;
  supports_reasoning: boolean;
  supports_instruct: boolean;
  supports_audio: boolean;
  supports_video: boolean;
  supports_tools: boolean;
  supports_browser: boolean;
  lifecycle: CatalogLifecycle;
  created_at: string;
  updated_at: string;
}

interface CatalogUnitRange {
  unit: PriceLine["unit"];
  min_amount_micro_usd: number;
  max_amount_micro_usd: number;
}

interface CatalogModelSummary {
  id: number;
  public_id: string;
  display_name: string;
  lifecycle: CatalogLifecycle;
  default_sell_price: CatalogPricing | null;
  cost_range: CatalogUnitRange[];
  offering_count: number;
  eligible_offering_count: number;
}

interface CatalogModelList {
  data: CatalogModelSummary[];
  total: number;
}

type CatalogSellSource = "override" | "default" | "none";
type CatalogCostSource = "manual" | "synced" | "legacy" | "none";

interface CatalogPriceInEffect<S extends string> {
  price: CatalogPricing | null;
  source: S;
  version_id: number | null;
}

interface CatalogOffering {
  id: number;
  public_id: string;
  model_id: number | null;
  provider_id: number;
  provider_name: string;
  provider_active: boolean;
  upstream_model_id: string;
  active: boolean;
  eligible: boolean;
  route_position: number | null;
  paused_at: string | null;
  paused_reason: "admin" | "missed_syncs" | null;
  missed_syncs: number;
  token_limits: CatalogTokenLimits | null;
  sell: CatalogPriceInEffect<CatalogSellSource>;
  cost: CatalogPriceInEffect<CatalogCostSource>;
}

interface CatalogModelDetail {
  model: CatalogModel;
  offerings: CatalogOffering[];
}

interface CatalogModelAttributes {
  display_name?: string;
  family?: string;
  description?: string;
  context_length?: number;
  max_completion_tokens?: number;
  supports_images?: boolean;
  supports_embeddings?: boolean;
  supports_reasoning?: boolean;
  supports_instruct?: boolean;
  supports_audio?: boolean;
  supports_video?: boolean;
  supports_tools?: boolean;
  supports_browser?: boolean;
}

interface CreateCatalogModelRequest extends CatalogModelAttributes {
  public_id: string;
  discovered_model_id?: number;
  default_price?: CatalogPricing;
  reason: string;
}

interface UpdateCatalogModelRequest extends CatalogModelAttributes {
  public_id?: string;
  reason: string;
}

interface CatalogLifecycleResult {
  model: CatalogModel;
  warnings: string[];
}

interface UpdateCatalogOfferingRequest {
  active?: boolean;
  paused?: boolean;
  token_limits?: CatalogTokenLimits;
  expected_upstream_model_id?: string;
  reason: string;
}

interface CatalogFirstOffering {
  offering_id: number;
  sell_price: CatalogPricing | null;
}

interface CatalogReorderResult {
  offerings: CatalogOffering[];
  before: CatalogFirstOffering | null;
  after: CatalogFirstOffering | null;
}

interface CatalogSellPriceVersion {
  id: number;
  model_id: number;
  offering_id: number | null;
  price: CatalogPricing;
  effective_from: string;
  superseded_at: string | null;
  open: boolean;
  created_by: number | null;
  reason: string;
}

interface CatalogSellPriceHistory {
  default: CatalogSellPriceVersion[];
  overrides: { offering_id: number; versions: CatalogSellPriceVersion[] }[];
}

interface CatalogCostVersion {
  id: number;
  offering_id: number;
  price: CatalogPricing;
  source: "legacy" | "synced" | "manual";
  effective_from: string;
  superseded_at: string | null;
  open: boolean;
  created_by: number | null;
  reason: string;
}

interface CatalogPricePreview {
  since: string;
  offering_ids: number[];
  requests: number;
  charged_usd: string;
  settled_requests: number;
  unsettled_estimate_usd: string;
  current_usd: string;
  proposed_usd: string;
  difference_usd: string;
  organizations: number;
  fallback_share: number;
  ambiguous_fallback_rows: number;
  voice_rows: number;
  unrateable_rows: number;
  unreported_rows: number;
  unknown_dialect_rows: number;
  unrated_units: PriceLine["unit"][];
}

interface SeenCostVersions {
  seen_synced_cost_id: number | null;
  seen_effective_cost_id: number | null;
}

interface CatalogCostDecisionRequest extends SeenCostVersions {
  accept: boolean;
  reason: string;
}

type CatalogDiscoveryView = "new" | "price_changed" | "gone";

interface CatalogDiscoveredModel {
  id: number;
  provider_id: number;
  upstream_model_id: string;
  reported_price: CatalogPricing | null;
  reported_limits: CatalogTokenLimits | null;
  suggested_model_public_id: string | null;
  offering_id: number | null;
  first_seen_at: string;
  last_seen_at: string;
  ignored_at: string | null;
  acknowledged_cost_version_id: number | null;
  missed_syncs?: number;
  paused_at?: string | null;
  effective_cost?: CatalogCostVersion | null;
  newest_synced_cost?: CatalogCostVersion | null;
}

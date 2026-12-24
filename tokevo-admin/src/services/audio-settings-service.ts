import { fetchJsonWithAuth } from "@tokevo/session/api-client";
import { notifyAdminWriteOccurred } from "@/stores/admin-store";

declare const TOKEVO_API_BASE_URL: string;

const BASE = `${TOKEVO_API_BASE_URL}v1/admin/audio-settings`;

export interface AudioSettings {
  speech_enabled: boolean;
  speech_model: string;
  speech_fallback_model: string;
  speech_voice: string;
  speech_format: string;
  speech_retries: number;
  speech_max_input_chars: number;
  realtime_enabled: boolean;
  realtime_transcription_model: string;
  realtime_max_session_seconds: number;
  realtime_idle_timeout_seconds: number;
  realtime_output_cap: number;
  realtime_max_sessions_per_org: number;
}

export type AudioField = keyof AudioSettings;

export interface AudioSettingsResponse {
  settings: AudioSettings;
  defaults: AudioSettings;
  sources: Record<AudioField, "admin" | "env" | string>;
  bounds: Partial<Record<AudioField, { min: number; max: number }>>;
  options: { voices: string[]; formats: string[] };
  hot: boolean;
}

export const audioSettingsService = {
  get: (): Promise<AudioSettingsResponse> => fetchJsonWithAuth<AudioSettingsResponse>(BASE),

  update: async (changes: Partial<AudioSettings>): Promise<AudioSettingsResponse> => {
    const result = await fetchJsonWithAuth<AudioSettingsResponse>(BASE, {
      method: "PUT",
      body: JSON.stringify(changes),
    });
    notifyAdminWriteOccurred();
    return result;
  },

  reset: async (): Promise<AudioSettingsResponse> => {
    const result = await fetchJsonWithAuth<AudioSettingsResponse>(`${BASE}/override`, {
      method: "DELETE",
    });
    notifyAdminWriteOccurred();
    return result;
  },
};

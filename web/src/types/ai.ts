/** Wire types of the AI summary API (see internal/model/ai.go). Every field the server may omit is optional. */

export type AIScope = "pr" | "node";
export type AIRiskLevel = "low" | "medium" | "high" | "";
export type AIState = "none" | "running" | "done" | "error" | "cancelled";

export interface AIProvider {
  id: string;
  name: string;
  command: string;
  available: boolean;
  version?: string;
}

export interface AIProviders {
  providers: AIProvider[];
  default: string;
}

export interface AIRisk {
  title: string;
  detail: string;
  nodeIds: string[];
}

export interface AIStep {
  nodeId: string;
  why: string;
}

export interface AIQuestion {
  text: string;
  nodeId?: string;
}

export interface AIUsage {
  inputTokens?: number;
  outputTokens?: number;
  cachedTokens?: number;
  costUsd?: number;
}

export interface AISummary {
  overview: string;
  riskLevel: AIRiskLevel;
  risks: AIRisk[];
  reviewOrder: AIStep[];
  questions: AIQuestion[];
  perNode?: Record<string, string>;
  omitted: string[];
  /** the model's text when it did not return the expected structure */
  raw?: string;
  scope: AIScope;
  nodeId?: string;
  provider: string;
  model?: string;
  headSha: string;
  generatedAt: string;
  durationMs: number;
  usage?: AIUsage;
  cached?: boolean;
}

export interface AIJob {
  jobId?: string;
  state: AIState;
  provider: string;
  scope: AIScope;
  nodeId?: string;
  startedAt?: string;
  partial?: string;
  result?: AISummary;
  error?: string;
}

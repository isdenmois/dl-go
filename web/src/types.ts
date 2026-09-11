export type TaskStatus = 'pending' | 'downloading' | 'paused' | 'failed' | 'completed'

export interface DownloadTask {
  id: string
  url: string
  status: TaskStatus
  retries: number
  size: number
  duration_ms: number
  speed_mbps: number
  error?: string
  filename?: string
  total_size: number
}

export interface Config {
  data_dir: string
  port: string
  speed_limit_mbps: number
  max_retries: number
  retry_base_delay_ms: number
  speed_presets: number[]
}

export interface AddResult {
  added: string[]
  errors: string[]
}

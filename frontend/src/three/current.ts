import type { VRMStage } from './VRMStage'

let current: VRMStage | null = null

export function setStage(stage: VRMStage | null) {
  current = stage
}

export function getStage(): VRMStage | null {
  return current
}

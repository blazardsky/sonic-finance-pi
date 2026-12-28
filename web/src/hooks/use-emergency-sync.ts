import { useEffect, useState } from "react"

import { apiJSON } from "@/lib/api"
import type { EmergencySync } from "@/types"

// The Emergency inbox's last sync, or null when there is none to show: the
// endpoint only exists when the Pi has the inbox configured, so an unconfigured
// household gets null and sees every screen exactly as before. The setter is
// for "Sincronizza ora", which answers with the new status.
export function useEmergencySync() {
  const [status, setStatus] = useState<EmergencySync | null>(null)
  useEffect(() => {
    apiJSON<EmergencySync>("/api/emergency/sync")
      .then(setStatus)
      .catch(() => setStatus(null))
  }, [])
  return [status, setStatus] as const
}

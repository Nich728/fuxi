import { useEffect, useRef } from 'react'
import { api } from '../api/client'
import type { Job } from '../api/types'

/**
 * Follows a background job (a CSV import, an HSK deck) until it finishes,
 * checking more slowly the longer it runs (0.5 s, growing to 4 s).
 * `onSettled` gets the finished job, or the error if it couldn't be read.
 */
export function useJob(jobId: number | undefined, onSettled: (job: Job | undefined, error?: Error) => void) {
  const settled = useRef(onSettled)
  useEffect(() => {
    settled.current = onSettled
  })

  useEffect(() => {
    if (jobId === undefined) return
    let live = true
    let delay = 500
    let timer: ReturnType<typeof setTimeout> | undefined
    const poll = async () => {
      try {
        const job = await api.job(jobId)
        if (!live) return
        if (job.status === 'queued' || job.status === 'running') {
          delay = Math.min(delay * 1.5, 4000)
          timer = setTimeout(poll, delay)
          return
        }
        settled.current(job)
      } catch (e) {
        if (live) settled.current(undefined, e as Error)
      }
    }
    poll()
    return () => {
      live = false
      clearTimeout(timer)
    }
  }, [jobId])
}

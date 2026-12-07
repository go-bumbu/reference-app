// Wire types of docs/openapi/api-v0.yaml. Hand-written like libs/client: keep
// them in step with the spec's schemas.

export interface Info {
    version: string
    buildTime: string
    commit: string
    goVersion: string
}

export interface Me {
    userId: string
    subject: string
    tenantId: string
    tenant: string
    // The API key of the request; never set for the web UI, which signs in
    // through the proxy.
    apiKey?: { id: string; name: string; scopes: string[] }
}

export interface Note {
    id: string
    createdBy: string
    title: string
    body: string
    createdAt: string
    // Ids of the tags the note carries, ascending.
    tagIds: number[]
}

export interface NoteInput {
    title: string
    body?: string
}

// A tag with its subtree. parentId is 0 for a tag at the root; children are in
// the order the users gave them.
export interface Tag {
    id: number
    parentId: number
    name: string
    children: Tag[]
}

// The body of POST /tags: parentId 0 (or absent) is the root; afterId is the
// sibling to place it after, 0 (or absent) first.
export interface TagInput {
    name: string
    parentId?: number
    afterId?: number
}

// The body of PATCH /tags/{tagId}: an absent field is left as it is.
export interface TagPatch {
    name?: string
    parentId?: number
    afterId?: number
}

// A job the server defines, with the caller's tenant's schedules of it.
export interface Job {
    name: string
    title: string
    description: string
    schedules: JobSchedule[]
}

// A cron schedule of a job; cron is the stored Quartz form (seconds first): 6 fields,
// or 7 with a year field (`*`, `?`, or a number, list, range or step of years from
// 1970 to 2261).
export interface JobSchedule {
    id: string
    cron: string
    enabled: boolean
    // Absent while the schedule is disabled, and on an enabled one whose cron never
    // fires again (its last date passed after it was saved).
    nextRunAt?: string
    createdAt: string
    updatedAt: string
}

// The body of POST /jobs/{jobName}/schedules.
export interface JobScheduleInput {
    cron: string
    enabled?: boolean
}

// The body of PATCH /jobs/{jobName}/schedules/{scheduleId}: absent fields stay.
export interface JobSchedulePatch {
    cron?: string
    enabled?: boolean
}

export type JobRunStatus =
    'waiting' | 'running' | 'complete' | 'failed' | 'panicked' | 'canceled' | 'cancel_error'

// The latest progress of a running run: total is 0 for a step of unknown size.
export interface JobProgress {
    done: number
    total: number
    stage?: string
}

export interface JobRun {
    id: string
    job: string
    status: JobRunStatus
    queuedAt: string
    startedAt?: string
    endedAt?: string
    // Present only while the run is running.
    progress?: JobProgress
}

// An API key of the signed-in user. scopes are "<area>:read" or
// "<area>:write"; usable is false for a key whose scopes the server no longer
// knows (it opens nothing, and only revoking it is left).
export interface ApiKey {
    id: string
    name: string
    scopes: string[]
    usable: boolean
    createdAt: string
    lastUsedAt: string | null
    expiresAt: string | null
}

// A key just created: the only time the server shows its token.
export interface ApiKeyCreated extends ApiKey {
    token: string
}

// The body of a new key; no expiresAt means one year from now.
export interface ApiKeyInput {
    name: string
    scopes: string[]
    expiresAt?: string
}

export type ApiKeyLevel = 'read' | 'write'

// An area a key can be granted, and its levels.
export interface ApiKeyScope {
    area: string
    levels: ApiKeyLevel[]
}

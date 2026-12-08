// Students who read lessons, watch their videos to the end and mark them completed.
// See ../README.md for how to run it.

import exec from 'k6/execution'
import { fail, sleep } from 'k6'
import { Counter } from 'k6/metrics'
import { Client, canLogIn, register } from './lib/api.js'
import { playVideo } from './lib/hls.js'
import {
  AUTH_INTERVAL_SECONDS,
  BASE_URL,
  LESSONS,
  LOADTEST_KEY,
  LOGIN_RATE,
  MAX_LOGIN_RATE_WITHOUT_KEY,
  MAX_DURATION,
  PASSWORD,
  MAX_READ_SECONDS,
  READ_WPM,
  SLICE,
  SPEED,
  USERS,
  emailFor,
} from './lib/config.js'

// How long to wait for Core to learn of a new enrollment (a Kafka event, usually ~1 s).
const ENROLLMENT_SYNC_TIMEOUT_MS = 15000

// Lessons marked completed; fewer than USERS * LESSONS means a session broke off.
const lessonsCompleted = new Counter('lessons_completed')
// Sessions that ended before all LESSONS lessons were completed (an error broke them off).
const sessionsIncomplete = new Counter('sessions_incomplete')

export const options = {
  scenarios: {
    students: {
      executor: 'per-vu-iterations',
      vus: USERS,
      iterations: 1,
      maxDuration: MAX_DURATION,
    },
  },
  ...(SLICE && { executionSegment: SLICE.segment, executionSegmentSequence: SLICE.sequence }),
  // Registration is paced by the gateway's auth limit, one user per AUTH_INTERVAL_SECONDS.
  setupTimeout: `${Math.ceil(USERS * AUTH_INTERVAL_SECONDS * 2) + 60}s`,
  thresholds: {
    http_req_failed: ['rate<0.01'],
    'http_req_duration{kind:api}': ['p(95)<500'],
    'http_req_duration{kind:playlist}': ['p(95)<1000'],
    'http_req_duration{kind:segment}': ['p(95)<1000'],
    'http_req_duration{kind:image}': ['p(95)<1000'],
    video_stalls: ['count==0'],
    video_failures: ['count==0'],
    auth_rate_limited: ['count==0'],
    sessions_incomplete: ['count==0'],
    // A slice runs only part of the students, so only an unsplit run knows the total.
    ...(!SLICE && { lessons_completed: [`count>=${USERS * LESSONS}`] }),
    checks: ['rate>0.99'],
  },
}

// setup registers the students and builds one ordered list of every published lesson,
// so each VU can start at a different one.
export function setup() {
  if (!PASSWORD) fail('LT_PASSWORD is required (at least 8 characters): pass -e LT_PASSWORD=...')
  if (LOGIN_RATE > MAX_LOGIN_RATE_WITHOUT_KEY && !LOADTEST_KEY) {
    fail(`LOGIN_RATE above ${MAX_LOGIN_RATE_WITHOUT_KEY} needs LOADTEST_KEY (the gateway's auth limit is 5/s per IP)`)
  }

  // Accounts are numbered from 0 and created in order, so if the last one exists, all do.
  if (canLogIn(emailFor(USERS - 1))) {
    console.log(`all ${USERS} accounts exist, skipping registration`)
  } else {
    for (let i = 0; i < USERS; i++) {
      register(emailFor(i))
      sleep(AUTH_INTERVAL_SECONDS)
    }
  }

  const client = new Client(emailFor(0))
  client.login()
  const lessons = []
  let cursor = ''
  do {
    const page = client.listCourses(cursor)
    for (const course of page.data) {
      const preview = client.coursePreview(course.id)
      const ordered = [...preview.lessons].sort((a, b) => a.sort_order - b.sort_order)
      for (const l of ordered) lessons.push({ courseId: course.id, lessonId: l.id })
    }
    cursor = page.next_cursor || ''
  } while (cursor)

  if (lessons.length === 0) {
    fail(`no published lessons at ${BASE_URL}: publish a course with at least one published lesson first`)
  }
  console.log(`${USERS} students, ${lessons.length} lessons, ${LESSONS} lessons per student, speed x${SPEED}, reading at most ${MAX_READ_SECONDS}s per lesson, ${LOGIN_RATE} logins/s${SLICE ? `, slice ${SLICE.index}/${SLICE.count}` : ''}`)
  // Each VU waits for its login slot, so setup's own auth requests must not use them up.
  sleep(AUTH_INTERVAL_SECONDS * 4)
  return { lessons }
}

export default function (data) {
  // Unique across slices, and interleaved, so every slice starts students at its share
  // of LOGIN_RATE and each student keeps its account however the run is split.
  const vu = exec.vu.idInTest // 1-based
  sleep((vu - 1) * AUTH_INTERVAL_SECONDS)
  const client = new Client(emailFor(vu - 1))
  client.login()

  // The catalog the student starts from, every page.
  let cursor = ''
  do {
    cursor = client.listCourses(cursor).next_cursor || ''
  } while (cursor)

  const all = data.lessons
  const start = (vu - 1) % all.length
  const contents = {} // courseId -> course content, loaded once per course like LessonPage
  let studied = 0
  try {
    for (let i = 0; i < LESSONS; i++) {
      const { courseId, lessonId } = all[(start + i) % all.length]
      if (!contents[courseId]) contents[courseId] = openCourse(client, courseId)
      const lesson = contents[courseId].lessons.find((l) => l.id === lessonId)
      if (!lesson) throw new Error(`lesson ${lessonId} is no longer in course ${courseId}`)
      studyLesson(client, courseId, lesson)
      studied++
    }
  } finally {
    if (studied < LESSONS) sessionsIncomplete.add(1)
  }
}

// openCourse does what CoursePage and LessonPage do: preview and enrollment status,
// enroll if needed, then the full content and the course progress.
function openCourse(client, courseId) {
  client.coursePreview(courseId)
  if (!client.enrollment(courseId).enrolled) {
    client.enroll(courseId)
    waitForCoreEnrollment(client, courseId)
  }
  const content = client.courseContent(courseId)
  client.courseProgress(courseId)
  return content
}

// Core learns of enrollments from Kafka; until then progress requests get 403.
function waitForCoreEnrollment(client, courseId) {
  const deadline = Date.now() + ENROLLMENT_SYNC_TIMEOUT_MS
  while (Date.now() < deadline) {
    if (client.courseProgress(courseId, true).status === 200) return
    sleep(0.5)
  }
  throw new Error(`Core did not see the enrollment in course ${courseId} within ${ENROLLMENT_SYNC_TIMEOUT_MS} ms`)
}

const thumbnailLink = /\/api\/v1\/media\/([0-9a-fA-F-]+)\/thumbnail/g

function studyLesson(client, courseId, lesson) {
  client.recordProgress(lesson.id, 'started')

  const media = (lesson.media || []).filter((m) => m.status === 'ready' && m.type)
  // Images in the text, image media and video posters, all loaded with the page.
  const imageIds = new Set(media.map((m) => m.id))
  for (const match of (lesson.content || '').matchAll(thumbnailLink)) imageIds.add(match[1])
  client.batchGet(
    [...imageIds].map((id) => `/media/${id}/thumbnail`),
    'GET /media/{id}/thumbnail',
    'image',
  )

  sleep(readingSeconds(lesson.content || ''))

  for (const m of media) {
    if (m.type === 'video') playVideo(client, courseId, m.id)
  }

  if (client.recordProgress(lesson.id, 'completed').status === 200) lessonsCompleted.add(1)
  client.courseProgress(courseId)
}

// readingSeconds is the time to read the text at READ_WPM, ±30 %, at most
// MAX_READ_SECONDS, divided by SPEED.
function readingSeconds(text) {
  const words = text.split(/\s+/).filter(Boolean).length
  const jitter = 0.7 + Math.random() * 0.6
  return Math.min((words / READ_WPM) * 60 * jitter, MAX_READ_SECONDS) / SPEED
}

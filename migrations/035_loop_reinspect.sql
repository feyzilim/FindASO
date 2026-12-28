-- Before 035 an expired parked job could close a task without a physical
-- attempt. Keep the request and its job history, then plan from current
-- evidence. Do not restart attempted failures or manual requests.
UPDATE loop_detail_tasks t SET phase='inspect',subtitle_id=NULL
FROM subtitle_requests q JOIN loop_requests l ON l.subtitle_id=q.id
WHERE t.subtitle_id=q.id AND q.state='failed' AND q.attempt_id IS NULL
    AND q.created_at<now()-interval '24 hours'
    AND NOT EXISTS(SELECT FROM http_attempts a WHERE a.subtitle_id=q.id);

-- No usable text used to leave an inspected source unpublished. Let the
-- regular inspector recompute the keys and replace only the open intake.
UPDATE loop_detail_tasks SET phase='inspect'
WHERE NOT published AND word_refs IS NOT NULL AND word_keys IS NULL;

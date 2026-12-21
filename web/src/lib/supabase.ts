import { createClient } from '@supabase/supabase-js';
import { SUPABASE_URL, SUPABASE_ANON_KEY } from './config';

// Anonymous, read-only client. No auth/session is used — the public pages read the
// stats and board endpoints, not the tables.
export const supabase = createClient(SUPABASE_URL, SUPABASE_ANON_KEY, {
	auth: { persistSession: false, autoRefreshToken: false },
	realtime: { params: { eventsPerSecond: 5 } }
});

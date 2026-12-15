import { createClient } from '@supabase/supabase-js';
import { SUPABASE_URL, SUPABASE_ANON_KEY } from './config';

// Anonymous, read-only client. No auth/session is used — all reads are gated by
// the public-sharing RLS policies (only is_public users' rows are visible).
export const supabase = createClient(SUPABASE_URL, SUPABASE_ANON_KEY, {
	auth: { persistSession: false, autoRefreshToken: false },
	realtime: { params: { eventsPerSecond: 5 } }
});

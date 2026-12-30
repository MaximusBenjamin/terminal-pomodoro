<svelte:head>
	<title>privacy · tpom</title>
</svelte:head>

<main>
	<header>
		<h1 class="brand">tpom <span class="who">privacy</span></h1>
		<a href="/board">← leaderboard</a>
	</header>

	<p>
		tpom is a study timer built around a shared public leaderboard. This page is about tpom with an
		account. Used offline, without one, it keeps your hours on your own computer.
	</p>

	<section class="card">
		<h2>Who runs it</h2>
		<p>tpom is run by Maximus Bakker.</p>
		<p>
			For questions, or about your data, write to
			<a href="mailto:mail@maxbakker.com">mail@maxbakker.com</a>.
		</p>
		<p>
			tpom keeps your account data because it is needed to provide the service you signed up for.
			Being on the public board rests on legitimate interest: tpom is a study timer built around a
			shared leaderboard. You have the right to object: <kbd>v</kbd> on the Settings tab takes you
			off the board at once, or write to
			<a href="mailto:mail@maxbakker.com">mail@maxbakker.com</a>.
		</p>
		<p>You must be at least 16 to make an account.</p>
	</section>

	<section class="card">
		<h2>What is stored</h2>
		<ul>
			<li>your email address, and your password only as a hash</li>
			<li>your name and time zone</li>
			<li>your goals and other settings</li>
			<li>your subjects, sessions and to-dos</li>
			<li>whether a timer is running, and when you were last seen</li>
			<li>groups you made or joined in older versions of tpom</li>
		</ul>
		<p>The sign-in service also keeps the internet address and program name of each sign-in.</p>
	</section>

	<section class="card">
		<h2>What is not sent</h2>
		<p>
			On macOS and Windows, tpom looks at how long the keyboard and mouse have been still, to ask
			“Still studying?”. It reads only that time, not what you type, and the time stays on your
			computer.
		</p>
	</section>

	<section class="card">
		<h2>Where it is</h2>
		<ul>
			<li>Supabase keeps the accounts and data, in the EU (Ireland, AWS eu-west-1).</li>
			<li>Cloudflare serves this website.</li>
			<li>
				Resend, a mail service, gets your email address when somebody asks for a password code
				for it, and stores it in the United States.
			</li>
			<li>GitHub: the app looks there for a new version.</li>
		</ul>
		<p>Like any web service, they see your internet address when you connect to them.</p>
	</section>

	<section class="card">
		<h2>Who sees it</h2>
		<p>
			<strong>If you are on the public board,</strong> anyone on the internet, also without an account,
			sees your name, hours, subjects, latest session, streak and whether you study now. People
			signed in to tpom also see when you joined, at what times of day you study and your last ten
			sessions.
		</p>
		<p>
			<strong>If you are not,</strong> other users and visitors see none of this.
		</p>
		<p>
			Sign-up in tpom asks whether to show you on the public board, with yes already filled in:
			pressing enter puts you on it, and you can answer no. <kbd>v</kbd> on the Settings tab hides
			you at once. A new account is not on the board before the question is answered. An account
			older than this choice is on it until you take it off.
		</p>
		<p>Your email address, to-dos and daily goal are never shown to others.</p>
		<p>Whoever runs tpom can see what is stored.</p>
	</section>

	<section class="card">
		<h2>Hide, export, delete</h2>
		<p>In the newest tpom, on the Settings tab:</p>
		<ul>
			<li>
				<kbd>v</kbd> puts you on the public board or takes you off. Hiding works at once; a page that
				is already open can show old data for up to a minute. What others copied cannot be called
				back.
			</li>
			<li><kbd>e</kbd> exports your data to files. <code>tpom export</code> does the same.</li>
			<li>
				<kbd>x</kbd> deletes your account, with your sessions, subjects, to-dos and settings. It cannot
				be undone.
			</li>
		</ul>
		<p>
			Exports and some other files tpom made stay on your computers; delete those yourself. Backups
			of the database still hold deleted data for a while; those copies are gone after at most 30
			days.
		</p>
	</section>

	<section class="card">
		<h2>Cookies</h2>
		<p>This website sets no cookies and has no trackers.</p>
	</section>
</main>

<style>
	main {
		max-width: 720px;
		margin: 0 auto;
		padding: 32px 20px 64px;
		display: flex;
		flex-direction: column;
		gap: 18px;
		line-height: 1.6;
	}
	header {
		display: flex;
		align-items: center;
		justify-content: space-between;
	}
	.brand {
		margin: 0;
		font-size: 1.3rem;
		color: var(--accent);
	}
	.who {
		margin-left: 10px;
		font-size: 1rem;
		font-weight: 400;
		color: var(--muted);
	}
	h2 {
		margin: 0 0 8px;
		font-size: 0.8rem;
		font-weight: 400;
		color: var(--muted);
		text-transform: uppercase;
		letter-spacing: 0.1em;
	}
	p,
	ul {
		margin: 0;
	}
	p + p,
	p + ul,
	ul + p {
		margin-top: 12px;
	}
	ul {
		padding-left: 20px;
	}
	kbd,
	code {
		font: inherit;
		color: var(--accent);
	}
</style>

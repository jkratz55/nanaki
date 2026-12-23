import type { Me } from '@/api/generated';

/** A regular user, who owns one team. */
export const developer: Me = {
  user: {
    id: '01a2a330-0000-7000-8000-000000000001',
    email: 'dev@example.com',
    name: 'Devin Developer',
    isAdmin: false,
  },
  teams: [
    {
      id: '01a2a330-0000-7000-8000-0000000000aa',
      slug: 'payments',
      name: 'Payments',
      role: 'owner',
    },
  ],
  csrfToken: 'token-of-dev',
};

/** An administrator without a team. */
export const administrator: Me = {
  user: {
    id: '01a2a330-0000-7000-8000-000000000002',
    email: 'admin@example.com',
    name: 'Ada Admin',
    isAdmin: true,
  },
  teams: [],
  csrfToken: 'token-of-admin',
};

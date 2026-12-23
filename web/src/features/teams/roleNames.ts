import type { TeamRole } from '@/api/generated';

/** What the roles in a team are called. */
export const roleNames: Record<TeamRole, string> = { member: 'Member', owner: 'Owner' };

/** The role that somebody does not have. */
export const otherRole: Record<TeamRole, TeamRole> = { member: 'owner', owner: 'member' };

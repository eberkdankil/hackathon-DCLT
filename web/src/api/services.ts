import { call } from './http';

export interface Ngo {
  id: number;
  name: string;
  email: string;
  cause: string;
  city: string;
  created_at: string;
}

export interface NewNgo {
  name: string;
  email: string;
  cause: string;
  city: string;
}

export interface Donation {
  id: number;
  ngo_id: number;
  amount: number;
  donor_name: string;
  status: string;
  created_at: string;
}

export interface NewDonation {
  ngo_id: number;
  amount: number;
  donor_name: string;
}

export interface DonationEvents {
  donation_id: number;
  event_id: string;
  event_type: string;
  created_at: string;
  published_at: string | null;
  attempts: number;
  last_error: string | null;
  processed_at: string | null;
  worker_tracking: 'redis' | 'unavailable';
}

export interface Volunteer {
  volunteer_id: string;
  name: string;
  email: string;
  ngo_id: number;
  registered_at: string;
}

export interface NewVolunteer {
  name: string;
  email: string;
  ngo_id: number;
}

export interface DonationServiceStatus {
  service: string;
  database: 'up' | 'down';
  redis: 'up' | 'down' | 'disabled';
  outbox?: { pending: number; oldest_pending_seconds: number };
}

export const api = {
  // ngo-service
  listNgos: () => call<Ngo[]>('ngo', 'GET', '/ngos'),
  getNgo: (id: number) => call<Ngo>('ngo', 'GET', `/ngos/${id}`),
  createNgo: (body: NewNgo) => call<Ngo>('ngo', 'POST', '/ngos', { body }),

  // donation-service
  listDonations: (limit = 8) => call<Donation[]>('donation', 'GET', `/donations?limit=${limit}`),
  createDonation: (body: NewDonation, idempotencyKey: string) =>
    call<Donation>('donation', 'POST', '/donations', { body, headers: { 'Idempotency-Key': idempotencyKey } }),
  donationEvents: (id: number) => call<DonationEvents>('donation', 'GET', `/donations/${id}/events`),

  // volunteer-service
  registerVolunteer: (body: NewVolunteer) => call<Volunteer>('volunteer', 'POST', '/volunteers', { body }),
  listVolunteers: (ngoId: number) => call<Volunteer[]>('volunteer', 'GET', `/volunteers/${ngoId}`),

  // saúde (painel)
  ngoReady: () => call<unknown>('ngo', 'GET', '/readyz', { timeoutMs: 3000 }),
  donationStatus: () => call<DonationServiceStatus>('donation', 'GET', '/status', { timeoutMs: 3000 }),
  volunteerReady: () => call<unknown>('volunteer', 'GET', '/readyz', { timeoutMs: 3000 }),
  workerHealth: () => call<unknown>('worker', 'GET', '/healthz', { timeoutMs: 3000 }),
};

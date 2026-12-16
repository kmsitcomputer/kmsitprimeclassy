import { http } from './client';
export async function listUsers(page = 1, filters = {}, signal) {
    const params = Object.fromEntries(Object.entries({ page, ...filters }).filter(([, v]) => v !== undefined && v !== ''));
    const { data } = await http.get('/users', { params, signal });
    return { users: data.data, meta: data.meta };
}
export async function getUser(id) {
    const { data } = await http.get(`/users/${id}`);
    return data.data;
}
export async function createUser(payload) {
    const { data } = await http.post('/users', payload);
    return data.data;
}
export async function convertToSalesKurir(id) {
    const { data } = await http.patch(`/users/${id}/convert-to-sales-kurir-sub`);
    return data.data;
}
export async function convertKorsalToKorsalKurirSub(id) {
    const { data } = await http.patch(`/users/${id}/convert-korsal-to-korsal-kurir-sub`);
    return data.data;
}
export async function updateUser(id, payload) {
    const { data } = await http.patch(`/users/${id}`, payload);
    return data.data;
}
/** Moves a sales rep to a different korsal, or a konsumen to a different sales rep — same agent branch only (see UserPolicy::update). */
export async function reassignReferral(userId, payload) {
    const { data } = await http.patch(`/users/${userId}/reassign-referral`, payload);
    return data.data;
}
/** Soft delete — super_admin only, never a super_admin target (see UserController::destroy). */
export async function deleteUser(id) {
    await http.delete(`/users/${id}`);
}

import { http } from "@/utils/http";

/** 登录接口响应（docs/api.md） */
export type LoginResult = {
  token: string;
  expires_at: string;
  user: {
    username: string;
    role: string;
  };
};

export type MeResult = {
  username: string;
  role: string;
};

/** 登录 */
export const getLogin = (data: { username: string; password: string }) => {
  return http.request<LoginResult>("post", "/api/v1/auth/login", { data });
};

/** 当前用户 */
export const getMe = () => {
  return http.request<MeResult>("get", "/api/v1/auth/me");
};

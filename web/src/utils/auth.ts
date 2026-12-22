/**
 * 认证信息存取：token 按需求存放在 localStorage，用户信息同样存 localStorage。
 * 不使用 Cookie，避免与后端只校验 Authorization 头的契约不一致。
 */

export interface DataInfo<T = number> {
  /** token */
  accessToken: string;
  /** token 过期时间（时间戳，毫秒） */
  expires: T;
  /** 用户名 */
  username?: string;
  /** 显示名称 */
  nickname?: string;
  /** 头像 */
  avatar?: string;
  /** 当前登录用户的角色 */
  roles?: Array<string>;
  /** 当前登录用户的按钮级别权限 */
  permissions?: Array<string>;
}

export interface LoginPayload {
  token: string;
  expires_at?: string;
  user?: {
    username?: string;
    role?: string;
  };
}

export const userKey = "applog-user-info";
export const TokenKey = "applog-token";

/** 获取原始 token 字符串 */
export function getToken(): string | null {
  try {
    return window.localStorage.getItem(TokenKey);
  } catch {
    return null;
  }
}

/** 获取缓存的用户信息 */
export function getUserInfo(): DataInfo<number> | null {
  try {
    const raw = window.localStorage.getItem(userKey);
    return raw ? JSON.parse(raw) : null;
  } catch {
    return null;
  }
}

/** 保存登录返回的 token 与用户信息 */
export function setToken(data: LoginPayload): DataInfo<number> {
  const expires = data.expires_at ? new Date(data.expires_at).getTime() : 0;
  const roles = data.user?.role ? [data.user.role] : [];
  const user: DataInfo<number> = {
    accessToken: data.token,
    expires: Number.isNaN(expires) ? 0 : expires,
    username: data.user?.username ?? "",
    nickname: data.user?.username ?? "",
    avatar: "",
    roles,
    permissions: roles.includes("admin") ? ["*:*:*"] : []
  };
  try {
    window.localStorage.setItem(TokenKey, data.token);
    window.localStorage.setItem(userKey, JSON.stringify(user));
  } catch {
    /* localStorage 不可用时忽略，页面会因缺少 token 回到登录页 */
  }
  return user;
}

/** 删除 token 与用户信息 */
export function removeToken() {
  try {
    window.localStorage.removeItem(TokenKey);
    window.localStorage.removeItem(userKey);
  } catch {
    /* ignore */
  }
}

/** 格式化 token（Authorization 头） */
export const formatToken = (token: string): string => {
  return "Bearer " + token;
};

/** 是否有按钮级别的权限（当前项目仅 admin 角色，保留模板骨架） */
export const hasPerms = (value: string | Array<string>): boolean => {
  if (!value) return false;
  const allPerms = "*:*:*";
  const permissions = getUserInfo()?.permissions ?? [];
  if (permissions.length === 1 && permissions[0] === allPerms) return true;
  const isAuths = typeof value === "string" ? permissions.includes(value) : value.every(v => permissions.includes(v));
  return isAuths;
};

import { defineStore } from "pinia";
import {
  type userType,
  store,
  router,
  resetRouter,
  routerArrays
} from "../utils";
import { getLogin, type LoginResult } from "@/api/user";
import { useMultiTagsStoreHook } from "./multiTags";
import { setToken, removeToken, getUserInfo, userKey } from "@/utils/auth";

const cached = getUserInfo();

export const useUserStore = defineStore("pure-user", {
  state: (): userType => ({
    // 头像
    avatar: cached?.avatar ?? "",
    // 用户名
    username: cached?.username ?? "",
    // 昵称
    nickname: cached?.nickname ?? "",
    // 页面级别权限
    roles: cached?.roles ?? [],
    // 按钮级别权限
    permissions: cached?.permissions ?? [],
    // 是否勾选了登录页的免登录
    isRemembered: false,
    // 登录页的免登录存储几天，默认7天
    loginDay: 7
  }),
  actions: {
    /** 存储头像 */
    SET_AVATAR(avatar: string) {
      this.avatar = avatar;
    },
    /** 存储用户名 */
    SET_USERNAME(username: string) {
      this.username = username;
    },
    /** 存储昵称 */
    SET_NICKNAME(nickname: string) {
      this.nickname = nickname;
    },
    /** 存储角色 */
    SET_ROLES(roles: Array<string>) {
      this.roles = roles;
    },
    /** 存储按钮级别权限 */
    SET_PERMS(permissions: Array<string>) {
      this.permissions = permissions;
    },
    /** 存储是否勾选了登录页的免登录 */
    SET_ISREMEMBERED(bool: boolean) {
      this.isRemembered = bool;
    },
    /** 设置登录页的免登录存储几天 */
    SET_LOGINDAY(value: number) {
      this.loginDay = Number(value);
    },
    /** 登入 */
    async loginByUsername(data: {
      username: string;
      password: string;
    }): Promise<LoginResult> {
      const res = await getLogin(data);
      const user = setToken(res);
      this.SET_USERNAME(user.username ?? "");
      this.SET_NICKNAME(user.nickname ?? "");
      this.SET_ROLES(user.roles ?? []);
      this.SET_PERMS(user.permissions ?? []);
      localStorage.setItem(userKey, JSON.stringify(user));
      return res;
    },
    /** 前端登出（不调用接口） */
    logOut() {
      this.username = "";
      this.roles = [];
      this.permissions = [];
      removeToken();
      useMultiTagsStoreHook().handleTags("equal", [...routerArrays]);
      resetRouter();
      router.push("/login");
    }
  }
});

export function useUserStoreHook() {
  return useUserStore(store);
}

import {
  SyncAccountBox as syncAccountBox,
  GetAccountBoxAccounts as getAccountBoxAccounts,
  LoginAccountBox as loginAccountBox,
  BeginAccountBoxVerify as beginAccountBoxVerify,
  SubmitAccountBoxVerify as submitAccountBoxVerify,
} from "../../bindings/FluentInstallWails/internal/app/app";
import type {
  AccountBoxAccount,
  AccountBoxResult,
  AccountBoxVerifyResult,
} from "../../bindings/FluentInstallWails/internal/app/models";

export type { AccountBoxAccount, AccountBoxResult, AccountBoxVerifyResult };

export async function SyncAccountBox(silent?: boolean): Promise<AccountBoxResult> {
  const result = await syncAccountBox(silent ?? false);
  return result ?? { success: false, message: "调用失败", accounts: [], version: 0, updated_at: "" };
}

export async function GetAccountBoxAccounts(): Promise<AccountBoxResult> {
  const result = await getAccountBoxAccounts();
  return result ?? { success: false, message: "调用失败", accounts: [], version: 0, updated_at: "" };
}

export async function LoginAccountBox(accountID: string): Promise<AccountBoxResult> {
  const result = await loginAccountBox(accountID);
  return result ?? { success: false, message: "上号失败", accounts: [], version: 0, updated_at: "" };
}

export async function BeginAccountBoxVerify(): Promise<AccountBoxVerifyResult> {
  const result = await beginAccountBoxVerify();
  return result ?? { success: false, message: "验证失败", verified: false, need_code: false, url: "", date: "" };
}

export async function SubmitAccountBoxVerify(code: string): Promise<AccountBoxVerifyResult> {
  const result = await submitAccountBoxVerify(code);
  return result ?? { success: false, message: "验证失败", verified: false, need_code: false, url: "", date: "" };
}

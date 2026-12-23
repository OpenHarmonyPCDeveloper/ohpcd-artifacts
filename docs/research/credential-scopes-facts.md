[English](../en/research/credential-scopes-facts.md) | 简体中文

核实日期：2026-12-22 至 2026-12-23（每条出处后写明读取日期）。结论一句话：npm 颗粒访问令牌能限定到选定的包或范围（scope）、也能限定到选定的组织，权限可选只读或读写，有效期最短 1 天，2025 年下半年以来经典令牌已全部吊销、带写权限的颗粒令牌最长 90 天；CNB 访问令牌能限定「使用范围」（指定仓库、指定制品库、仅公开仓库/制品库）和「授权范围」，但在制品库上能不能操作要同时看用户的角色和令牌的权限，有效期能设多长文档没有写明；上游适配清单是 GitHub 仓库 `ohos-python/ohos-python-support-list` 里的 Markdown 文件 `support_list.md`（经 GitHub Pages 发布），写权限属于能向这个仓库提交的人，具体是谁从组件仓库看不出，需要问清单的维护方。

说明：英文原文照抄，只去掉链接标记；中文原文照抄。引文里的分项列表、表格行有时用分号或空格连成一行，原文的换行不保留。只写读到的事实，读不到或文档没写的集中在最后一节。

## 一、npm 的颗粒访问令牌（granular access token）

### 结论

1. 能限定到选定的包、选定的范围（例如 `@ohos-ports`）：能。建令牌时选「Only select packages and scopes」，最多选 50 个包或范围的组合。能限定到选定的组织：能，最多 50 个组织；但组织权限只用于管理组织的设置、团队和用户，不包含发布该组织管理的包的权限。
2. 权限：对包和范围有四档——No access、Read-only、Read and write (publish and stage)、Read and write (stage only)；对组织有三档——No access、Read-only、Read and write。没有单独的「只能发布」一档：要发布某个包，就是给选定的包或范围「Read and write (publish and stage)」。令牌的权限不会超过建它的那个用户。
3. 有效期：能限定；最短是「至少 1 天以后」。最长在文档页面上没有写；2025 年 9 月、11 月、12 月的官方公告写的是：带写权限的颗粒令牌最长 90 天，新建的默认 7 天。
4. 2025 年下半年以来的改变：经典令牌（classic token）先停止新建（2025-11-05），后全部永久吊销（2025-12-09）；带写权限的新令牌默认要求两步验证，另加一个默认不勾选的「Bypass 2FA」选项；已有的带写权限颗粒令牌有效期被压到 90 天以内；2026 年又加了「只能暂存（stage only）」的令牌，并宣布带 Bypass 2FA 的令牌将不能直接发布。

### 事实与出处

npm 文档页是 https://docs.npmjs.com/about-access-tokens 与 https://docs.npmjs.com/creating-and-viewing-access-tokens ，对应的源文件在 GitHub 仓库 `npm/documentation` 的 `main` 分支：`content/integrations/integrating-npm-with-external-services/about-access-tokens.mdx` 与同目录的 `creating-and-viewing-access-tokens.mdx`。下面写「about 页」「creating 页」指这两份源文件。

**能限定到什么范围**

- 事实：颗粒令牌能限定包和范围、组织、有效期、IP 地址段。出处：about 页，读取日期 2026-12-22。原文："Granular access tokens allow you to restrict access provided to the token based on what you want to use the token for. With granular access tokens, you can: Restrict which packages and scopes a token has access to; Grant tokens access to specific organizations; Set a token expiration date; Limit token access based on IP address ranges"（原文是六项的列表，这里只引前四项并用分号连起来）。
- 事实：可以只选特定的包或范围，数量上限 50。出处：creating 页，读取日期 2026-12-22。原文："**Only select packages and scopes** to choose up to 50 specific packages or scopes to give the token access to. Then select specific packages or scopes from the dropdown menu."；about 页原文："Each token can access up to 50 organizations, and up to either 50 packages, 50 scopes, or a combination of 50 packages and scopes."
- 事实：不选特定包时是「当前账号能访问的全部包」。出处：creating 页，读取日期 2026-12-22。原文："**All Packages** to grant the token access to all packages the user account has access to."
- 事实：组织访问是可选的，可以选特定组织。出处：creating 页，读取日期 2026-12-22。原文："(Optional) In the **Organizations** section, configure your token's access to organizations." 与 "Under **Select organizations**, select the organizations you want to grant your token access to."
- 事实：给了组织权限也不等于能发布该组织管理的包。出处：about 页，读取日期 2026-12-22。原文："When you give a token access to an organization, the token can only be used for managing organization settings and teams or users associated with the organization. It does not give the token the right to publish packages managed by the organization."
- 事实：令牌属于用户账号，权限不超过用户本人；用户失去权限时令牌同时失去。出处：about 页，读取日期 2026-12-22。原文："You can create up to 1000 granular access tokens on your npm account." 与 "Access tokens are tied to users’ permission; hence it cannot have more permission than the user at any point in time. If a user has their access revoked from a package or an org., their granular access token will also have its access revoked from those packages or org."

**权限有哪几种**

- 事实：对包和范围有四档。出处：creating 页，读取日期 2026-12-22。原文："In the **Permissions** dropdown menu, select **No access**, **Read-only**, **Read and write (publish and stage)**, or **Read and write (stage only)**."
- 事实：两档读写的区别。出处：creating 页，读取日期 2026-12-22。原文："**Read and write (publish and stage)** lets the token publish new package versions directly to the registry." 与 "**Read and write (stage only)** lets the token stage new versions for a maintainer to review and promote, but not publish them directly."
- 事实：对组织有三档。出处：creating 页，读取日期 2026-12-22。原文："In the **Permissions** dropdown menu, select **No access**, **Read-only**, or **Read and write**."
- 事实：「只能暂存」的令牌仍然能改 dist-tag、把版本标记为弃用，不是只读令牌。出处：about 页，读取日期 2026-12-22。原文："A stage-only token **can**: Stage a new package version for review, using `npm stage publish`; Deprecate package versions; Move dist-tags"；"A stage-only token **cannot**: Publish a new package version directly. Attempting to publish a new version fails with the error `E_STAGE_REQUIRED`."（原文是分项列表，这里用分号连起来）。
- 事实：还有一个「Bypass 2FA」开关，建令牌时默认关。出处：about 页，读取日期 2026-12-22。原文："The Bypass 2FA capability applies to tokens with write access and is set to false by default at token creation."
- 事实：命令行 `npm token create` 的文档也列出同样的选项。出处：`npm/documentation` 仓库 `main` 分支 `content/cli/v12/commands/npm-token.mdx`（v11 的同名文件措辞相同，v10、v9 没有这些内容），读取日期 2026-12-22。原文："When creating a Granular Access Token with `npm token create`, this limits the token access to specific packages."；"When creating a Granular Access Token with `npm token create`, this limits the token access to specific scopes. Provide a scope name (with or without @ prefix)."；"When creating a Granular Access Token with `npm token create`, sets the permission level for packages and scopes. Options are "read-only", "read-write", "read-write-stage-only", or "no-access"."

**有效期**

- 事实：有效期是建令牌的第 9 步，可选预置选项或自定义日期；最短 1 天。出处：creating 页，读取日期 2026-12-22。原文："In the **Expiration** field, select a token expiration period from the dropdown menu. You can choose from predefined options or select Custom to specify a custom expiration date using the date picker." 与 "The date must be at least 1 day in the future."（同页第 5 到第 8 步的开头都写了 "(Optional)"，这一步没有写。）
- 事实：about 页对有效期的表述。出处：about 页，读取日期 2026-12-22。原文："You can set how long your token is valid for, at least one day in the future."
- 事实：命令行建令牌时不写天数，由服务端决定默认有效期。出处：`content/cli/v12/commands/npm-token.mdx`，读取日期 2026-12-22。原文："When creating a Granular Access Token with `npm token create`, this sets the expiration in days. If not specified, the server will determine the default expiration."
- 事实：带写权限的令牌最长 90 天。出处：GitHub Changelog，https://blog.github.com/changelog/2025-12-09-npm-classic-tokens-revoked-session-based-auth-and-cli-token-management-now-available/ ，读取日期 2026-12-22。原文："When setting up these tokens, you may enable Bypass 2FA for noninteractive automated workflows and set appropriate expiration (write tokens limited to 90 days maximum)."

**2025 年下半年以来的改变（按公告日期）**

- 2025-09-29，公布计划。出处：https://blog.github.com/changelog/2025-09-29-strengthening-npm-security-important-changes-to-authentication-and-token-management/ ，读取日期 2026-12-22。原文："Starting in mid-October, all newly created write-enabled granular access tokens for npm will have: A default expiration of seven days, reduced from 30 days. A maximum expiration of 90 days, which used to be unlimited."；"Existing granular tokens will continue working with their current expiration dates, giving you time to transition."；"Over the next five weeks, we will: Revoke all existing legacy classic tokens for npm publishers. Disable legacy classic token generation on npmjs.com permanently."；时间表原文："Early October: New token lifetime limits and TOTP changes take effect for npm publishers." 与 "Mid-November: Classic npm tokens revoked and generation disabled."
- 2025-11-05，停止新建经典令牌。出处：https://blog.github.com/changelog/2025-11-05-npm-security-update-classic-token-creation-disabled-and-granular-token-changes/ ，读取日期 2026-12-22。原文："New npm classic tokens can no longer be created through the npmjs.com website, CLI, or API."；"Existing npm classic tokens continue to work until November 19, 2025."；"The npm token create CLI command no longer generates npm classic tokens."；"New npm tokens with write permissions now enforce 2FA by default."；"A new Bypass 2FA option is available for CI/CD workflows (unchecked by default)."；"All npm existing granular tokens with write permissions are now capped at 90-day maximum lifetime."；"Existing tokens set to expire after February 3, 2026 have been adjusted to expire on that date."
- 2025-12-09，经典令牌全部吊销，命令行可以管理颗粒令牌。出处：https://blog.github.com/changelog/2025-12-09-npm-classic-tokens-revoked-session-based-auth-and-cli-token-management-now-available/ ，读取日期 2026-12-22。原文："We've permanently revoked all existing npm classic tokens. They can no longer authenticate, be recreated, or be recovered."；"Starting today, when you use npm login you'll receive a two-hour session token instead of long-lived tokens."；"This new CLI tool provides the ability to create, list, and revoke granular tokens directly from your terminal, eliminating the need to visit the npm website for token management."
- 文档页现在对经典令牌的表述。出处：about 页，读取日期 2026-12-22。原文："As of November 2025, only Granular access tokens are supported. Legacy access tokens have been removed."（公告写的永久吊销日期是 2025-12-09，文档页写的是「As of November 2025」，两处说法照抄。）
- 2026-07-08 与 2026-07-31，带 Bypass 2FA 的颗粒令牌不能再做账号、组织、包的管理操作。出处：https://blog.github.com/changelog/2026-07-31-restricting-npm-bypass-2fa-granular-access-tokens/ ，读取日期 2026-12-22。原文："npm granular access tokens (GATs) configured to bypass 2FA can no longer perform sensitive account, org, and package management actions. These now require an interactive 2FA challenge"。
- 2026-09-18，新增「Read and write (stage only)」。出处：https://blog.github.com/changelog/2026-09-18-stage-only-npm-tokens-for-safer-automation/ ，读取日期 2026-12-22。原文："You can now select Read and write (stage only) when creating an npm granular access token. This lets your automated workflows stage package versions for review without giving the token permission to publish new versions directly to the npm registry."；"This release is opt-in and doesn’t change existing tokens or their direct-publish capabilities."
- 2026-12-14，宣布带 Bypass 2FA 的令牌将不能直接发布，目标是 2027-02-28。出处：https://blog.github.com/changelog/2026-12-14-npm-ending-bypass-2fa-direct-publishing-feb-28-2027-whats-next-ga/ ，读取日期 2026-12-22。原文："npm is targeting February 28, 2027, to end direct publishing with granular access tokens (GATs) that bypass two-factor authentication (2FA). When the change takes effect, npm will automatically expire all bypass-2FA GATs with direct-publishing access."（about 页写的是 "will be removed in January 2027"，2026-07-31、2026-09-18 两条公告写的目标是 2027 年 1 月，最新这条写的是 2027-02-28，各处说法照抄。）
- 2025-07-31，标题为「npm trusted publishing with OIDC is generally available」。出处：GitHub Changelog 2025 年列表 https://blog.github.com/changelog/2025/ ，读取日期 2026-12-22。只读到了标题，正文没有读。

## 二、CNB（cnb.cool）的访问令牌

### 结论

1. 能限定范围。建访问令牌时有「使用范围」和「授权范围」两项；文档举的使用范围的例子是「指定仓库、指定制品库、仅公开仓库/制品库」，「授权范围」是接口权限，可以只读也可以读写。能不能限定到「某个组织」，文档没有写明。
2. 默认权限：公开的组织、仓库、制品库、任务集默认只读；私有的仓库、制品库默认没有权限；账号相关权限默认没有。访问令牌关联用户，继承用户的权限。
3. 有效期：有「到期时间」一项，过期后不能用；能设多长、最短多长、能不能不设，文档没有写明。
4. 制品库（pypi.cnb.cool 的 PyPI 仓库、conan.cnb.cool 的 Conan 仓库等）用访问令牌登录时，用户名固定是 `cnb`、密码填令牌；能不能查询、拉取、推送、删除，要同时满足「用户的角色有对应权限」和「令牌的 `registry-package` 授权范围包含对应操作」，令牌还限定在使用范围之内。所以不是只看令牌本身的范围。
5. 另有一种「部署令牌」：只读，使用范围由创建时所在的层级（组织设置、仓库设置或制品库设置）决定，不能用来发布、上传制品。

### 事实与出处

以下页面都在 docs.cnb.cool，读取日期都是 2026-12-22。网页地址以 `.html` 结尾，文档站同时提供同路径的 `.md` 版本，下面的中文原文取自 `.md` 版本。

**访问令牌的参数与默认权限**

- 事实：访问令牌用于认证代码仓库、制品库、OpenAPI 等；建令牌时有五项参数；公开资源默认只读、私有资源默认没有权限。出处：https://docs.cnb.cool/zh/guide/access-token.html （原文取自 https://docs.cnb.cool/zh/guide/access-token.md ）。原文："**访问令牌** 用于认证云原生构建平台的资源访问（代码仓库、制品库、OpenAPI 等）。"；参数："* **令牌名称**：唯一标识 * **到期时间**：过期后无法使用 * **使用范围**：可访问的仓库类型 * **授权范围**：可操作权限 * **常见场景**：根据场景快速初始化授权范围"（原文是分项列表，这里用空格连起来）；默认权限："访问令牌创建后，**公开**的组织/仓库/制品库/任务集默认拥有只读权限，**私有**仓库/制品库默认无权限，账号相关权限默认无权限。如需操作私有资源，请额外勾选对应的授权范围。"
- 事实：用令牌访问仓库和制品库时的用户名、密码填法；调 OpenAPI 的方式。出处同上。原文："访问代码仓库和制品库时，用户名固定为 `cnb`，密码填访问令牌。"；"访问 OpenAPI 时，将令牌以 `Bearer` 方式放进 `Authorization` 请求头"。
- 事实：访问令牌关联用户。出处：https://docs.cnb.cool/zh/guide/deploy-key.html （原文取自同路径 `.md`）。对照表原文："| 对比项   | 部署令牌           | 访问令牌           |" "| 权限    | 仅只读            | 可配置读写或只读    |" "| 使用范围 | 由创建时的资源层级决定 | 关联用户权限       |" "| 用户属性 | 不具备用户属性，仅关联资源 | 关联用户，继承用户权限 |"

**使用范围能限定到什么**

- 事实：使用范围可以指定仓库、指定制品库、仅公开仓库/制品库；不在范围内时，公开资源仍可拉取、其余操作拒绝，私有资源全部拒绝。出处：https://docs.cnb.cool/zh/artifact/intro.html （原文取自 https://docs.cnb.cool/zh/artifact/intro.md ）「权限管控」一节。原文："4. 在策略 3 允许操作的基础上，若 `访问令牌` 指定了使用范围（如指定仓库、指定制品库、仅公开仓库/制品库），且此范围与被访问的资源匹配，则返回实际授权范围；否则需要检查被操作资源的可见性："，其后两条："* 如果被访问的资源为公开，拉取操作仍然会被允许，其余操作被拒绝；" "* 如果被访问的资源为私有，全部操作均会被拒绝。"
- 事实：Docker、Helm、OCI 制品库不能在「指定制品库」里选，要选「指定仓库」。出处同上。原文："另外，「使用范围」中「指定制品库」无法选中 Docker、Helm 和 OCI 制品库，需选择「指定仓库」，然后再配置「常见场景」为「制品库」即可。"

**授权范围（接口权限）**

- 事实：制品库相关的授权范围名。出处同上（制品库介绍页）。原文："`访问令牌` 的权限，只需要关注「授权范围」registry 部分即可。"；"「常见场景」选择「制品库」时，默认只会授权 `registry-package` 的读写权限。"；"若需要通过命令行工具删除制品（例如：npm unpublish），则需要勾选 `registry-package-delete` 的读写权限。"
- 事实：文档里有一张列出授权范围名称与可选读写类型的表，共 27 行，其中制品库相关的 5 行如下，其余 22 行在后面只列名称。出处：https://docs.cnb.cool/zh/oauth/developer.html （原文取自同路径 `.md`）的「可授权范围」表。这张表在讲 OAuth 应用的页面里，讲的是 OAuth 应用能申请的范围；个人访问令牌的「授权范围」是不是同一份名单，访问令牌页面没有写明。表中制品库相关的五行原文："| registry-package      | 只读/读写 | 访问制品                                     |" "| registry-package-delete | 读写   | 删除制品                                     |" "| registry-security     | 只读     | 制品安全、License、SBOM 数据                  |" "| registry-manage       | 只读/读写 | 制品库成员与制品库设置                         |" "| registry-delete       | 读写     | 删除制品库                                   |"。其余 22 行的名称是：`repo-code`、`repo-pr`、`repo-issue`、`repo-notes`、`repo-release`、`repo-commit-status`、`repo-cnb-trigger`、`repo-cnb-history`、`repo-cnb-detail`、`repo-npc-start`、`repo-basic-info`、`repo-manage`、`repo-delete`、`repo-security`、`account-profile`、`account-email`、`account-engage`、`group-resource`、`group-manage`、`group-delete`、`mission-delete`、`mission-manage`。
- 事实：流水线里内置的临时令牌 `CNB_TOKEN` 的权限按触发事件分三类；其中「开启工作模式的 NPC 事件」与「其他可信事件」带 `registry-package:rw`，「未开启工作模式的 NPC 事件或其他不可信事件」只带 `registry-package:r`。出处：https://docs.cnb.cool/zh/build/build-in-env.html （原文取自同路径 `.md`）。原文："流水线运行期间的临时令牌，结束后自动销毁，可用于代码和制品的拉取与推送，以及 API 调用。"；表中原句："| `registry-package:rw` | 制品库读写         |" 与 "| `registry-package:r` | 制品库只读      |"

**制品库登录时的授权规则**

- 事实：授权由用户角色和令牌权限共同决定。出处：https://docs.cnb.cool/zh/artifact/intro.html 「权限管控」一节。原文："当通过命令行工具读写制品时，操作能否获得授权，由用户的`角色`和请求所携带的`访问令牌`权限共同决定。"；"访问令牌缺失时，系统视为匿名访问，操作权限会受限。"；"1. 登录操作，`访问令牌`有效，允许登录，否则拒绝。"；"2. 匿名操作，仅允许拉取公开制品库制品，其余操作被拒绝。"；"3. 查询、拉取、推送制品操作，要求用户角色拥有对应权限，且访问令牌的 `registry-package` 授权范围包含对应操作，则允许，否则拒绝。删除操作类似。"；"5. 用户、令牌、被访问资源任何一项处于非正常状态（如被冻结），全部操作会被拒绝。携带错误的访问令牌（令牌登录之后过期也会被视为非正常令牌），即使是拉取公开制品库的制品，也会被拒绝。"
- 事实：用户角色对制品操作的权限。出处同上。表中原句："| 公开制品库制品 | 拉取  | 任何人都可以拉取，无需登录鉴权 |" "| 公开制品库制品 | 推送  | 开发者及以上                   |" "| 公开制品库制品 | 删除  | 管理员及以上                   |" "| 私有制品库制品 | 拉取  | 访客及以上，需登录鉴权         |" "| 私有制品库制品 | 推送  | 开发者及以上                   |" "| 私有制品库制品 | 删除  | 管理员及以上                   |"
- 事实：PyPI 仓库的凭据填法。出处：https://docs.cnb.cool/zh/artifact/pypi.html （原文取自同路径 `.md`）。原文："# YOUR_TOKEN: 访问令牌的 password; REPO_URL: 制品库地址"；twine 配置里 "username: cnb" 与 "# 访问令牌的 password"；"password: <YOUR_TOKEN>"。推送与拉取用的是同一组用户名和令牌，页面没有为推送单列别的权限。
- 事实：Conan 仓库的凭据填法。出处：https://docs.cnb.cool/zh/artifact/conan.html （原文取自同路径 `.md`）。原文："conan remote login -p <YOUR_TOKEN> <REMOTE_NAME> cnb"。
- 事实：npm 仓库的凭据填法（令牌放在 `_authToken`）。出处：https://docs.cnb.cool/zh/artifact/npm.html （原文取自同路径 `.md`）。原文："//<REPO_URL_SUFFIX>:_authToken=<YOUR_TOKEN>"；"2. 使用交互式登录命令，您的 username 为 `cnb`，password 为访问令牌"。

**有效期**

- 事实：访问令牌有「到期时间」，过期后不能用；部署令牌有「过期时间」，到期自动失效。出处：https://docs.cnb.cool/zh/guide/access-token.md 与 https://docs.cnb.cool/zh/guide/deploy-key.md 。原文："* **到期时间**：过期后无法使用"（访问令牌）；"* **过期时间**：到期后令牌自动失效"（部署令牌）。

**部署令牌**

- 出处：https://docs.cnb.cool/zh/guide/deploy-key.md 。原文："登录后，进入「组织设置 / 仓库设置 / 制品库设置 → 部署令牌 → 添加部署令牌」"；"* **部署令牌不适用于写操作（如发布、上传制品）"；"* **私有仓库/私有制品库**：默认无权限，需手动勾选授权范围"；"* **公开仓库/公开制品库**：默认有只读权限"。

## 三、上游适配清单（Python 的支持列表）的写权限在谁手里

### 结论

1. 组件仓库从 `https://ohos-python.github.io/ohos-python-support-list/support_list.md` 取这份清单，这是 `internal/config/config.go` 里 `Support.ListURL` 的默认值；8 个分类文件的默认地址在同一仓库 `ohos-python/ohos-python-support-list` 的 `main` 分支的 `data/categories` 下。设置文件里的 `support.list_url` 可以改掉这个地址；部署机上的设置文件有没有改，从仓库里看不出。
2. 它的形式是代码仓库里的一个 Markdown 文件（`support_list.md`，内容是一张 Markdown 表格），通过 GitHub Pages 发布成网址。它不是在线表格，也不是接口。
3. 按这个形式，能改这份清单的是能向 GitHub 仓库 `ohos-python/ohos-python-support-list`（属于 GitHub 组织 `ohos-python`）提交并推送的人。具体是哪些人，从组件仓库里看不出，需要问清单的维护方。

### 事实与出处

组件仓库指制品采集组件的仓库 `ohpcd-artifacts`，读取时的提交是 `79e5e89a63d0084a5c2a8e9eeab97c4f9c626a5d`，读取日期 2026-12-22。只读了代码和说明文档，没有改任何文件，没有打开名字像 `.env`、`*token*`、`*secret*`、`*credential*` 的文件。

**从哪个地址取**

- 出处：`internal/config/config.go` 第 79 到 87 行、第 144 到 152 行。原文（第 80 行）：``ListURL          string `yaml:"list_url"`           // 上游适配清单（Markdown）``；（第 145 行）：`ListURL:          "https://ohos-python.github.io/ohos-python-support-list/support_list.md",`；（第 146 行）：`CategoryBase:     "https://raw.githubusercontent.com/ohos-python/ohos-python-support-list/main/data/categories",`。
- 事实：设置文件里的 `support.list_url` 可以覆盖默认值。出处：同文件第 178 到 189 行（`Load` 函数：文件不存在时只用默认值，文件里写了的项覆盖默认值）；`README.md` 第 100 行："| `support.list_url`、`support.category_base`、`support.npm_search_url`、`support.gh_contents_url`、`support.gh_raw_base`、`support.npm_downloads_base` | 见 `internal/config` 的 `Default()` | 上游支持列表、分类文件、npm 搜索接口、无需适配清单的目录与原始文件、npm 下载量接口的地址 |"。
- 事实：取数与解析的代码在 `internal/jobs/support.go`：`syncPython` 用 `c.Get(ctx, cfg.Support.ListURL, nil)` 取清单，交给 `ParseSupportMarkdown` 解析；解析时只看以 `|` 开头的行，只取前 5 格（序号、库名、版本号、是否需要迁移、最终成功日期），同一个库名出现多次时保留第一行，「是否需要迁移」只能是「是」或「否」。出处：`internal/jobs/support.go` 第 38 到 80 行、第 755 到 763 行。注释原文（第 49、50 行）："解析上游适配清单的表格：前 5 列逐字（序号、库名、版本号、是否需要迁移、最终成功日期），之后的列不取。跳过表头、分隔行、坏行；同一个库名出现多次时保留第一行。"
- 事实：定时任务运行 `ohpcd-artifacts support`，没有带 `--config`，设置文件走默认路径。出处：`deploy/systemd/ohpcd-support-sync.service`，原文：`ExecStart=/opt/ohpcd-artifacts/bin/ohpcd-artifacts support`；`README.md` 第 53 到 60 行写明 `--config <设置文件>` 的默认值是 "/etc/ohpcd-artifacts/config.yaml"（第 56 行）。仓库里没有登记任何设置文件的样例（`git ls-files` 里没有 `.yaml`、`.yml` 文件）。

**它是什么形式**

- 事实：清单文件本身是 Markdown，开头是一张表。出处：https://ohos-python.github.io/ohos-python-support-list/support_list.md ，读取日期 2026-12-22（HTTP 200，类型 `text/markdown; charset=utf-8`，815,089 字节）。原文（第 1 行）："# 已支持的python包"；（表头）："| 序号 | 库名 | 版本号 | 是否需要迁移 | 最终成功日期 | 已适配 Python 版本 |"。文件里有第 6 列，组件只取前 5 列。
- 事实：这个网址是 GitHub 仓库 `ohos-python/ohos-python-support-list` 经 GitHub Pages 发布的；仓库根目录有 `support_list.md`、`index.html`、`.nojekyll`。出处：GitHub 公开接口 https://api.github.com/repos/ohos-python/ohos-python-support-list/contents/ 与 https://api.github.com/repos/ohos-python/ohos-python-support-list ，读取日期 2026-12-22。接口返回：`"full_name": "ohos-python/ohos-python-support-list"`、`"private": false`、`"visibility": "public"`、`"fork": false`、`"archived": false`、`"default_branch": "main"`、`"pushed_at": "2026-12-18T06:10:58Z"`、所有者 `"login": "ohos-python"`、`"type": "Organization"`；组织接口 https://api.github.com/users/ohos-python 返回 `"public_repos": 5`、`"created_at": "2026-08-16T07:40:15Z"`。
- 事实：上游仓库的说明写明清单是人工维护的基础数据源，更新后要提交并推送才会发布到 GitHub Pages；仓库里有从 Excel 或 CSV 文件导入的脚本。出处：上游仓库 `main` 分支的 `README.zh-CN.md`（经 https://api.github.com/repos/ohos-python/ohos-python-support-list/contents/README.zh-CN.md 读取），读取日期 2026-12-23。原文（第 47 到 49 行）："├── support_list.md     # 基础数据源（人工维护）"、"├── import_excel.py     # Excel/CSV → 在线核验 CNB → 合并清单 → 生成网页数据"；（第 69 行）："脚本文件名为 `import_excel.py`。它会联网核验 CNB，更新 `support_list.md`、`cnb_verification.json` 和网页 `data/` 数据，不修改输入文件，也不会自动提交或推送 Git。"；（第 162 行）："本地更新完成后刷新页面即可；GitHub Pages 需提交并推送项目后发布。"

**按它的形式，谁有写权限**

- 事实：清单是这个 GitHub 仓库里的文件，改清单就是改这个文件并推送到仓库（或由仓库接收合并请求）；上游说明也写了「需提交并推送项目后发布」。出处：同上两条（仓库文件列表、`README.zh-CN.md` 第 162 行）。
- 事实：哪些人对这个仓库有提交或推送权限——从组件仓库里看不出，需要问清单的维护方。GitHub 的公开接口只能看仓库属于组织 `ohos-python`，看不到成员和协作者名单。公开的提交者统计接口 https://api.github.com/repos/ohos-python/ohos-python-support-list/contributors （读取日期 2026-12-22）只返回 1 个账号（`YhZhao0312`，1 次提交）；这个接口统计的是提交作者，不是有写权限的人的名单。
- 事实：上游说明里没有写用来导入的 Excel 表格放在哪里、由谁维护，也没有写协作者名单或联系方式。出处：`README.zh-CN.md` 全文（按行拆开共 177 行，读取日期 2026-12-23），按「在线表格、腾讯文档、金山、WPS、共享、贡献、协作者、所有者、维护者、联系、反馈、Issue、pull、许可」等词逐行查找，一行也没有命中；文件开头只有标题（第 1 行 "# OpenHarmony Python 包支持列表"）和在线查看链接（第 5 行 "[通过 GitHub Pages 在线查看支持列表](https://ohos-python.github.io/ohos-python-support-list/)"）。

## 四、没有查到或文档没有写明的

**npm**

- 文档页没有列出有效期的预置选项分别有哪些天数的选项。
- 只读令牌的有效期最长是多少，文档页和读到的公告都没有写（公告写的是「write-enabled」「with write permissions」的令牌最长 90 天）。
- 现在还能不能建不过期的颗粒令牌：文档页没有出现「不过期」的选项，也没有明文写「不能」；2025-09-29 的公告只写了写权限令牌的「最大 90 天，以前是不限」。
- 有没有不属于某个用户账号的组织级令牌或机器人账号令牌：没有查到。
- 用命令行能不能建颗粒令牌：creating 页写 "You cannot create granular access tokens from the CLI currently. You must use the website to generate these types of tokens."，而 `content/cli/v12/commands/npm-token.mdx` 写的是用 `npm token create` 建 Granular Access Token，2025-12-09 的公告也写命令行可以建、列出、吊销颗粒令牌。两处文档说法不同，照实记录。
- `npmjs.com` 上建令牌的页面要登录才能看，没有读；页面上的实际选项（预置的有效期、范围的选法）没有核对。
- 2025-07-31「npm trusted publishing with OIDC is generally available」只读到标题。

**CNB**

- 访问令牌的「使用范围」能不能限定到某个组织：访问令牌页面只写了「可访问的仓库类型」，制品库页面举的例子是「指定仓库、指定制品库、仅公开仓库/制品库」，没有出现「指定组织」。文档没有写明。
- 访问令牌有效期能不能限定到某个天数、最短多长、最长多长、能不能不设：文档只写了「到期时间：过期后无法使用」。文档没有写明。
- 个人访问令牌的「授权范围」完整名单：访问令牌页面没有列出；读到的范围名称来自制品库页面（`registry-package`、`registry-package-delete`）、流水线内置令牌的权限表和 OAuth 应用页面的「可授权范围」表，后者是否就是个人访问令牌的可选项，文档没有写明。
- 制品库页面写「访问令牌的权限，只需要关注『授权范围』registry 部分即可」，但没有逐个说明 `registry-security`、`registry-manage`、`registry-delete` 各管哪些命令行操作。
- 创建访问令牌的页面 `https://cnb.cool/profile/token` 需要登录，取不到（没有用任何账号登录）；页面上的实际选项没有核对。
- 文档里提到的 Open API 文档地址 `https://api.cnb.cool` 与 `https://api.cnb.cool/swagger.json`：`swagger.json` 取到了，但其中没有查到授权范围名称，没有提供更多信息。

**上游适配清单**

- 哪些人能向仓库 `ohos-python/ohos-python-support-list` 提交：从组件仓库里看不出，需要问清单的维护方。
- 部署机上的设置文件（默认路径 `/etc/ohpcd-artifacts/config.yaml`）有没有改过 `support.list_url`：仓库里没有登记设置文件的内容，从仓库里看不出；本底稿写的「从哪个地址取」是代码里的默认值。
- 上游说明提到的 Excel 或 CSV 文件存放在哪里、由谁维护：上游说明没有写，没有查到。

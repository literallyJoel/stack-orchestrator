# Changelog

## [0.1.1](https://github.com/literallyJoel/stack-orchestrator/compare/v0.1.0...v0.1.1) (2026-12-19)


### Bug Fixes

* **agents:** keep version-managed Node on PATH during installs ([#43](https://github.com/literallyJoel/stack-orchestrator/issues/43)) ([53c5b34](https://github.com/literallyJoel/stack-orchestrator/commit/53c5b347728cd43ceced221d7a27f827a55edb1e))
* **ssh:** find local SSH helpers after desktop launch ([#42](https://github.com/literallyJoel/stack-orchestrator/issues/42)) ([a5cdce9](https://github.com/literallyJoel/stack-orchestrator/commit/a5cdce9a21534d5679af58522468217d90e9f692))

## 0.1.0 (2026-12-18)


### Features

* **agents:** manage CLI sign-in and attribute overlays to agents ([#10](https://github.com/literallyJoel/stack-orchestrator/issues/10)) ([134a34f](https://github.com/literallyJoel/stack-orchestrator/commit/134a34f65e8cd3f1855cf49612cebf6a99de82d4))
* **api:** define what plugins can do on servers and desktops ([#4](https://github.com/literallyJoel/stack-orchestrator/issues/4)) ([feaf5ec](https://github.com/literallyJoel/stack-orchestrator/commit/feaf5ec78baa46c770a876a01fc649acc59ead1c))
* **deploy-migrations:** run database migrations before switching traffic ([#30](https://github.com/literallyJoel/stack-orchestrator/issues/30)) ([a0be372](https://github.com/literallyJoel/stack-orchestrator/commit/a0be3722fde9b8c0bad2cbad2654d75944a9d82a))
* **deploy:** expose rollout and rollback history through the core logging API ([#33](https://github.com/literallyJoel/stack-orchestrator/issues/33)) ([2711c6d](https://github.com/literallyJoel/stack-orchestrator/commit/2711c6de341f444cdaaf64210c845655320e9d53))
* **deploy:** switch traffic between revisions and roll back deployments ([#14](https://github.com/literallyJoel/stack-orchestrator/issues/14)) ([13a63f9](https://github.com/literallyJoel/stack-orchestrator/commit/13a63f958f89ef59e7e97717aeebc45ae862b99d))
* **desktop:** host local plugins and connect through saved transports ([#7](https://github.com/literallyJoel/stack-orchestrator/issues/7)) ([f0eff9f](https://github.com/literallyJoel/stack-orchestrator/commit/f0eff9f288e64b62d7484d6097b4c8c74a0b1bee))
* **git:** review branches and pull requests and sync multiple repositories ([#19](https://github.com/literallyJoel/stack-orchestrator/issues/19)) ([2decb18](https://github.com/literallyJoel/stack-orchestrator/commit/2decb18ff5decfd301502c66e7924223f535b651))
* **handoff:** run repository tasks through agent providers ([#11](https://github.com/literallyJoel/stack-orchestrator/issues/11)) ([82e6842](https://github.com/literallyJoel/stack-orchestrator/commit/82e68427cc9334d0ec477f98bb3f63c7c9a5ed8a))
* **logs:** search and follow Compose logs alongside plugin events ([#34](https://github.com/literallyJoel/stack-orchestrator/issues/34)) ([74ddfc1](https://github.com/literallyJoel/stack-orchestrator/commit/74ddfc108ba587990783c3a7eaa0b6f19bdcabaa))
* **mcp:** serve workspace tools and relay desktop agent requests ([#13](https://github.com/literallyJoel/stack-orchestrator/issues/13)) ([ac3e8ba](https://github.com/literallyJoel/stack-orchestrator/commit/ac3e8ba061269f2f17cce63f984934c48416b91e))
* **overlays:** share and import individual overlays ([#23](https://github.com/literallyJoel/stack-orchestrator/issues/23)) ([8947a2d](https://github.com/literallyJoel/stack-orchestrator/commit/8947a2dc18b9d3ba7fcdab65e1cd08a77450ecd9))
* **overlays:** switch running checkouts and park work in overlays ([#1](https://github.com/literallyJoel/stack-orchestrator/issues/1)) ([6392ea6](https://github.com/literallyJoel/stack-orchestrator/commit/6392ea6e8f68a3c00c91ed2dd31f94f8b5490f0a))
* **plugins:** let independent log sources and viewers share a common interface ([#32](https://github.com/literallyJoel/stack-orchestrator/issues/32)) ([aa31129](https://github.com/literallyJoel/stack-orchestrator/commit/aa31129d5535f948fbe4a7d4778114d81406ab8f))
* **plugins:** validate manifests and install versioned plugins ([#2](https://github.com/literallyJoel/stack-orchestrator/issues/2)) ([8591341](https://github.com/literallyJoel/stack-orchestrator/commit/8591341d0edc41258fa20486bf32624cc56c8d1e))
* run Compose stacks and manage Git worktrees from the desktop ([654b404](https://github.com/literallyJoel/stack-orchestrator/commit/654b404838a7b7815ac6167c5dbd64c691a02aa3))
* **server:** expose workspace services, temporary overlays and CLI tools ([#6](https://github.com/literallyJoel/stack-orchestrator/issues/6)) ([8958c3a](https://github.com/literallyJoel/stack-orchestrator/commit/8958c3a8427a8afc729c5b4480b1ebc1d8be846f))
* **ssh:** connect to remote hosts and install the server ([#15](https://github.com/literallyJoel/stack-orchestrator/issues/15)) ([8681e3d](https://github.com/literallyJoel/stack-orchestrator/commit/8681e3da7593838014572610561387583a1f8f9a))
* **stacks:** add diagnostics, settings export and deployment hooks ([#3](https://github.com/literallyJoel/stack-orchestrator/issues/3)) ([85bc44d](https://github.com/literallyJoel/stack-orchestrator/commit/85bc44d21548d1672e8a3d61fb62df21b49b357a))
* **t3:** connect threads to overlays and accept handoffs ([#12](https://github.com/literallyJoel/stack-orchestrator/issues/12)) ([98ac243](https://github.com/literallyJoel/stack-orchestrator/commit/98ac2432f674af04e50ef4f1fc17e7de4799def7))
* **t3:** show handoffs and agent links when their providers are available ([#18](https://github.com/literallyJoel/stack-orchestrator/issues/18)) ([fe5ef86](https://github.com/literallyJoel/stack-orchestrator/commit/fe5ef86e6f0674edbe18b5f042f19da4c5e835e3))
* **tailscale:** connect to devices over SSH and serve HTTPS on the tailnet ([#29](https://github.com/literallyJoel/stack-orchestrator/issues/29)) ([aa89536](https://github.com/literallyJoel/stack-orchestrator/commit/aa89536ca378a9f50601c636edfa1108a87b0215))
* **ui:** load plugin screens and manage workspace settings ([#8](https://github.com/literallyJoel/stack-orchestrator/issues/8)) ([2b91d32](https://github.com/literallyJoel/stack-orchestrator/commit/2b91d32fe1a4b6d3074a3e4e283a2006c8e68975))
* **ui:** share formatting and live queries across plugin screens ([#5](https://github.com/literallyJoel/stack-orchestrator/issues/5)) ([43e61d8](https://github.com/literallyJoel/stack-orchestrator/commit/43e61d85d9fbe12dca61314526ac2c94d6706ade))
* **updates:** install and update the app, server and plugins ([#20](https://github.com/literallyJoel/stack-orchestrator/issues/20)) ([7f44595](https://github.com/literallyJoel/stack-orchestrator/commit/7f445958a4393873f98a728692b6c4c638bc214e))
* **web:** monitor stacks and control browser access by role ([#9](https://github.com/literallyJoel/stack-orchestrator/issues/9)) ([9427239](https://github.com/literallyJoel/stack-orchestrator/commit/94272390c7317f83796b6968056f02c6b0a0afc7))
* **web:** preview Docker cleanup and refresh dashboard disk usage ([#22](https://github.com/literallyJoel/stack-orchestrator/issues/22)) ([393400a](https://github.com/literallyJoel/stack-orchestrator/commit/393400a9d6169764f5734e4851fb0f550535c005))
* **web:** show compact dashboard cards and history in display mode ([#25](https://github.com/literallyJoel/stack-orchestrator/issues/25)) ([9ea357f](https://github.com/literallyJoel/stack-orchestrator/commit/9ea357fc3b9e777dc4208274d7adc06cfff79261))


### Bug Fixes

* **plugins:** prevent duplicate methods and reserved plugin names ([#17](https://github.com/literallyJoel/stack-orchestrator/issues/17)) ([834537a](https://github.com/literallyJoel/stack-orchestrator/commit/834537aa8185b11ba30e99ec81f2513d8628174c))

# DiscordScreenShare

Utilitário Windows que rehabilita **somente o compartilhamento de tela** do Discord.
O utilitário usa a biblioteca `winproc` para localizar os processos `Discord.exe`.
A opção permanente grava no LevelDB local do Discord o override do experimento
`2026-08-video-guard` com `variantId=0`. Nesse bundle, a variante 0 usa
`defaultConfig.videoEnabled=true`.

O programa não cria uma webcam fake e não altera a enumeração de dispositivos de vídeo.

## Uso

**Inicie o Discord antes de executar a aplicação.** O programa verifica se algum
processo `Discord.exe` está em execução na inicialização e informa um erro caso
nenhum processo seja encontrado.

```bat
go run .
```

Antes de apresentar o menu, o programa lê uma **cópia temporária** do LevelDB para
verificar se o override permanente já foi aplicado. Isso permite consultar o estado
sem encerrar o Discord e sem gravar no banco real.

O menu exibe a descrição da alteração e as opções:

1. **Liberar apenas dessa vez** — aplica um override de sessão no renderer em
   execução, sem encerrar o Discord e sem gravar no LevelDB permanente. O
   utilitário lê o token temporário do overlay na memória do renderer e usa o
   Discord RPC local (`OVERLAY`) para despachar
   `APEX_EXPERIMENT_SESSION_OVERRIDE_CREATE` com `variantId=0`.
2. **Liberar permanente** — exibida quando o override ainda não foi aplicado.
   Quando o override já está aplicado, a segunda opção é **Desfazer liberação permanente**.
S. **Sair** — fecha a aplicação sem encerrar o Discord.

Na opção 2, o programa encerra os processos do Discord para liberar o LevelDB:

- **Liberar permanente** grava o override do Apex;
- **Desfazer liberação permanente** remove somente o override do video guard,
  preservando os demais overrides.

A opção 1 é temporária: o override de sessão desaparece quando o Discord é
encerrado. A opção 2 continua sendo a única que grava ou remove a configuração
permanente no LevelDB.

Depois de qualquer gravação ou remoção na opção 2, reinicie o Discord para
carregar a nova configuração.

Para testar em uma cópia do banco, mantenha o Discord em execução e informe o
caminho da cópia com `-db`:

```bat
go run . -db "C:\caminho\para\leveldb-copia"
```

> A opção 2 encerra todos os processos `Discord.exe`, inclusive renderer,
> GPU, utility e crashpad. Faça backup do perfil antes se houver trabalho não salvo.

## Compilação

Execute o script na raiz do projeto:

```bat
build.bat
```

O executável será gerado em `bin\discord-screenshare.exe`. A pasta `bin/` é ignorada
pelo Git.

## Debug no VS Code

Abra a pasta do projeto no VS Code com a extensão Go instalada e selecione a
configuração **Debug DiscordScreenShare** em `.vscode/launch.json`. O debug usa o
terminal integrado para permitir a escolha no menu.

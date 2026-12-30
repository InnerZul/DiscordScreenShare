# DiscordScreenShare

Utilitário Windows que rehabilita **somente o compartilhamento de tela** do Discord.
A opção permanente usa a biblioteca `winproc` para localizar os processos `Discord.exe`
e grava no LevelDB local do Discord o override do experimento `2026-08-video-guard`
com `variantId=0`. Nesse bundle, a variante 0 usa `defaultConfig.videoEnabled=true`.

O programa não cria uma webcam fake e não altera a enumeração de dispositivos de vídeo.

## Uso

**Inicie o Discord antes de executar a aplicação.** O programa verifica se algum
processo `Discord.exe` está em execução na inicialização e informa um erro caso
nenhum processo seja encontrado.

```bat
go run .
```

O menu exibe a descrição da alteração e duas opções:

1. **Liberar apenas dessa vez** — implementação pendente; o Discord continua em execução.
2. **Liberar permanente** — usa a implementação atual de gravação no LevelDB.

Na opção permanente, o programa encerra os processos do Discord para liberar o
LevelDB, grava o override e solicita que o Discord seja reiniciado.

Para testar em uma cópia do banco, mantenha o Discord em execução e informe o
caminho da cópia com `-db`:

```bat
go run . -db "C:\caminho\para\leveldb-copia"
```

> A opção permanente encerra todos os processos `Discord.exe`, inclusive renderer,
> GPU, utility e crashpad. Faça backup do perfil antes se houver trabalho não salvo.

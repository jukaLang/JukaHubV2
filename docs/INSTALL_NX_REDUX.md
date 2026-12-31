# Installing JukaHub on Stock OS and NX Redux

This guide covers two supported setups:

- **Stock OS** — the firmware the device ships with.
- **NX Redux** — the custom firmware, where your ROMs and box art already live.

JukaHub is one folder on the SD card in both cases. Nothing is flashed and
nothing is replaced.

## Stock OS

1. Download `JukaHub-Trimui.zip` from
   [Releases](https://github.com/jukaLang/JukaHubV2/releases/latest).
2. Power off the handheld and put its SD card in your computer.
3. Unzip the download. It contains one folder, `JukaHub-Trimui`.
4. Drag that folder into the card's `Apps` folder. Renaming it to `JukaHub`
   is optional.
5. Put the card back, power on, open **Apps → JukaHub**.

If JukaHub does not appear in **Apps**, reboot: the stock launcher scans
`Apps/` only at boot. Check that the folder contains `launch.sh` and
`JukaHub` directly inside it.

Prefer not to drag folders by hand? Use the installer:

```sh
scripts/install-sdcard.sh /path/to/sdcard
```

or on Windows:

```powershell
scripts/install-sdcard.ps1 -SdCard D:\
```

## NX Redux

NX Redux keeps your ROMs, saves and box art where they are. JukaHub reads them
in place, so nothing has to move.

Apps on NX Redux are launched through a custom shell script. JukaHub ships one
as `launch-nx.sh` in the `Apps/JukaHub` folder. Use it instead of `launch.sh`.

1. Download `JukaHub-Trimui.zip` from
   [Releases](https://github.com/jukaLang/JukaHubV2/releases/latest).
2. Power off the handheld and put its SD card in your computer.
3. Unzip the download. It contains one folder, `JukaHub-Trimui`.
4. Copy that folder into the card's `Apps` folder as `Apps/JukaHub`.
   Do not move or rename your existing `Roms`, `BIOS`, `Saves` or media
   folders: JukaHub reads them where they are.
5. Make sure `launch-nx.sh` is executable:

   ```sh
   chmod +x /mnt/SDCARD/Apps/JukaHub/launch-nx.sh
   ```

6. In NX Redux's app menu, point the JukaHub entry at `launch-nx.sh`
   (or copy `launch-nx.sh` over `launch.sh` if the menu only reads
   `launch.sh`).
7. Power on and open **Apps → JukaHub**.

`launch-nx.sh` sets `JUKAHUB_HOST=nextui` and `SHARED_USERDATA_PATH` so
JukaHub uses NX Redux's layout and does not try to lend out the SD card or
start the stock firmware OSD.

## Notes for both setups

- Keep the folder whole: `launch.sh` / `launch-nx.sh` and the `JukaHub`
  program must sit directly inside `Apps/JukaHub`.
- On first start JukaHub downloads `yt-dlp` and `ffmpeg` (Wi-Fi needed,
  once ever).
- To uninstall, delete the `Apps/JukaHub` folder.
- Logs are in `Apps/JukaHub/errors.txt`.

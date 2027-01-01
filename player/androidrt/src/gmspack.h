/* gmspack.h — the Google Play Services shim install hook.
 *
 * jnibase.c calls apak_gmsInstall() once from apak_jniDefineBase(), after the
 * framework classes exist. The shim defines the GMS/Firebase classes real
 * apps reach for at startup as working classes (a phantom row only said the
 * class exists, and the first call into it aborted the app).
 */
#ifndef APK_GMSPACK_H
#define APK_GMSPACK_H

void apak_gmsInstall(void);

#endif

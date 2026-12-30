package dev.firstlightui.plugins.tailnet

import android.content.Intent
import android.net.Uri
import android.os.Handler
import android.os.Looper
import androidx.annotation.Keep
import androidx.fragment.app.FragmentActivity
import com.nativephp.mobile.bridge.BridgeFunction
import com.nativephp.mobile.bridge.BridgeResponse
import com.nativephp.mobile.lifecycle.NativePHPLifecycle
import com.nativephp.mobile.utils.NativeActionCoordinator
import java.io.File
import java.lang.ref.WeakReference
import java.util.concurrent.Executors
import java.util.concurrent.TimeUnit
import org.json.JSONObject

@Keep
private object TailnetNative {
    init { System.loadLibrary("firstlight_tailnet") }

    external fun call(action: String, directory: String, hostName: String, authKey: String): String
}

/** One node per process. Rebind events when NativePHP recreates the activity. */
object TailnetFunctions {
    private val main = Handler(Looper.getMainLooper())
    private val worker = Executors.newSingleThreadScheduledExecutor()
    @Volatile private var target = WeakReference<FragmentActivity>(null)
    @Volatile private var snapshot: Map<String, Any> = mapOf("state" to "stopped")
    private val joining = setOf("starting", "needs_login", "needs_machine_auth")

    init {
        NativePHPLifecycle.on(NativePHPLifecycle.Events.ON_RESUME) {
            synchronized(this) { if (snapshot["state"] == "running") recover("check") }
        }
    }

    private fun recover(action: String) {
        val next = invoke(action, "")
        if (next != snapshot) {
            publish(next)
            if (next["state"] in joining) watch(next)
        }
    }

    private fun publish(next: Map<String, Any>) {
        snapshot = next
        val payload = JSONObject(next).toString()
        main.post {
            // Never deliver superseded login links or credentials.
            if (("authUrl" in next || "proxyCredential" in next) && snapshot !== next) return@post
            val activity = target.get() ?: return@post
            if (!activity.isDestroyed && !activity.isFinishing) {
                NativeActionCoordinator.dispatchEvent(
                    activity, "FirstlightUI\\Tailnet\\Events\\TailnetStateChanged", payload
                )
            }
        }
    }

    private fun invoke(action: String, dir: String, host: String = "", key: String = ""): Map<String, Any> {
        return try {
            val json = JSONObject(TailnetNative.call(action, dir, host, key))
            json.keys().asSequence().associateWith { json.get(it) }
        } catch (_: LinkageError) {
            mapOf("state" to "error", "error" to "Tailnet native library is missing or incompatible.")
        }
    }

    // Poll only while joining. A sign-out or a new start invalidates previous work.
    private fun watch(expected: Map<String, Any>) {
        worker.schedule({
            synchronized(this) {
                if (snapshot === expected) {
                    val next = invoke("status", "")
                    if (next != expected) publish(next)
                    if (snapshot["state"] in joining) watch(snapshot)
                }
            }
        }, if (expected["state"] == "starting") 200 else 1000, TimeUnit.MILLISECONDS)
    }

    class Start(private val activity: FragmentActivity) : BridgeFunction {
        init { target = WeakReference(activity) }

        override fun execute(parameters: Map<String, Any>): Map<String, Any> = synchronized(TailnetFunctions) {
            if (snapshot["state"] !in joining && snapshot["state"] != "running") {
                val dir = File(activity.noBackupFilesDir, "tailnet").absolutePath
                val host = parameters["hostName"] as? String ?: "nativephp-app"
                val key = parameters["authKey"] as? String ?: ""
                publish(invoke("start", dir, host, key))
                if (snapshot["state"] in joining) watch(snapshot)
            }
            BridgeResponse.success(snapshot)
        }
    }

    class Restart(activity: FragmentActivity) : BridgeFunction {
        init { target = WeakReference(activity) }

        override fun execute(parameters: Map<String, Any>): Map<String, Any> = synchronized(TailnetFunctions) {
            if (snapshot["state"] in setOf("running", "starting", "error")) recover("restart")
            BridgeResponse.success(snapshot)
        }
    }

    class Status(activity: FragmentActivity) : BridgeFunction {
        init { target = WeakReference(activity) }

        override fun execute(parameters: Map<String, Any>): Map<String, Any> = synchronized(TailnetFunctions) {
            BridgeResponse.success(snapshot)
        }
    }

    /** Only open the current node's link. Never accept or log a caller-supplied URL. */
    class OpenLogin(private val activity: FragmentActivity) : BridgeFunction {
        init { target = WeakReference(activity) }

        override fun execute(parameters: Map<String, Any>): Map<String, Any> = synchronized(TailnetFunctions) {
            val current = if (snapshot["state"] == "needs_login") invoke("status", "") else snapshot
            val url = current["authUrl"] as? String
            val opened = if (current["state"] == "needs_login" && url != null && !activity.isDestroyed && !activity.isFinishing) {
                try {
                    activity.startActivity(Intent(Intent.ACTION_VIEW, Uri.parse(url)))
                    true
                } catch (_: RuntimeException) {
                    false
                }
            } else false
            BridgeResponse.success(mapOf("opened" to opened))
        }
    }

    class SignOut(private val activity: FragmentActivity) : BridgeFunction {
        init { target = WeakReference(activity) }

        override fun execute(parameters: Map<String, Any>): Map<String, Any> = synchronized(TailnetFunctions) {
            publish(invoke("stop", File(activity.noBackupFilesDir, "tailnet").absolutePath))
            BridgeResponse.success(snapshot)
        }
    }
}

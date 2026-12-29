package dev.firstlightui.plugins.tailnet

import android.os.Handler
import android.os.Looper
import androidx.annotation.Keep
import androidx.fragment.app.FragmentActivity
import com.nativephp.mobile.bridge.BridgeFunction
import com.nativephp.mobile.bridge.BridgeResponse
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
    private var snapshot: Map<String, Any> = mapOf("state" to "stopped")

    private fun publish(next: Map<String, Any>) {
        snapshot = next
        val payload = JSONObject(next.filterKeys { it == "state" || it == "ip4" || it == "error" }).toString()
        main.post {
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
    private fun watch(starting: Map<String, Any>) {
        worker.schedule({
            synchronized(this) {
                if (snapshot === starting) {
                    val next = invoke("status", "")
                    if (next["state"] == "starting") watch(starting) else publish(next)
                }
            }
        }, 200, TimeUnit.MILLISECONDS)
    }

    class Start(private val activity: FragmentActivity) : BridgeFunction {
        init { target = WeakReference(activity) }

        override fun execute(parameters: Map<String, Any>): Map<String, Any> = synchronized(TailnetFunctions) {
            if (snapshot["state"] != "starting" && snapshot["state"] != "running") {
                val dir = File(activity.noBackupFilesDir, "tailnet").absolutePath
                val host = parameters["hostName"] as? String ?: "nativephp-app"
                val key = parameters["authKey"] as? String ?: ""
                publish(invoke("start", dir, host, key))
                if (snapshot["state"] == "starting") watch(snapshot)
            }
            BridgeResponse.success(snapshot)
        }
    }

    class Status(activity: FragmentActivity) : BridgeFunction {
        init { target = WeakReference(activity) }

        override fun execute(parameters: Map<String, Any>): Map<String, Any> = synchronized(TailnetFunctions) {
            BridgeResponse.success(snapshot)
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

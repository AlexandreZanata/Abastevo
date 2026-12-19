package com.anpfuel.app.di

import android.content.Context
import androidx.core.app.NotificationManagerCompat
import com.anpfuel.app.push.FirebaseSetup
import com.anpfuel.app.push.FirebaseWeekNoticeTopicClient
import com.anpfuel.app.push.WeekNoticeTopic
import com.anpfuel.app.push.WeekNoticeTopicPrefs
import com.anpfuel.domain.notification.SystemNotificationPoster
import dagger.Module
import dagger.Provides
import dagger.hilt.InstallIn
import dagger.hilt.android.qualifiers.ApplicationContext
import dagger.hilt.components.SingletonComponent
import javax.inject.Singleton

@Module
@InstallIn(SingletonComponent::class)
object PushModule {

    @Provides
    @Singleton
    fun weekNoticeTopic(@ApplicationContext context: Context, poster: SystemNotificationPoster): WeekNoticeTopic =
        WeekNoticeTopic(
            configured = FirebaseSetup.options != null,
            canPost = { poster.canPost() && NotificationManagerCompat.from(context).areNotificationsEnabled() },
            client = FirebaseWeekNoticeTopicClient(context),
            state = WeekNoticeTopicPrefs(context),
        )
}

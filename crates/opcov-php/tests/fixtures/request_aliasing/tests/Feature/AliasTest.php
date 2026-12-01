<?php

namespace Tests\Feature;

use Tests\TestCase;

class AliasTest extends TestCase
{
    public function test_a_url_saved_and_restored_many_times_keeps_its_route(): void
    {
        $url = route('profile.show');
        if (isset($url)) { $saved = $url; }
        if (isset($saved)) { $url = $saved; }
        if (isset($url)) { $saved = $url; }
        if (isset($saved)) { $url = $saved; }
        if (isset($url)) { $saved = $url; }
        if (isset($saved)) { $url = $saved; }
        if (isset($url)) { $saved = $url; }
        if (isset($saved)) { $url = $saved; }
        if (isset($url)) { $saved = $url; }
        if (isset($saved)) { $url = $saved; }
        if (isset($url)) { $saved = $url; }
        if (isset($saved)) { $url = $saved; }
        if (isset($url)) { $saved = $url; }
        if (isset($saved)) { $url = $saved; }
        if (isset($url)) { $saved = $url; }
        if (isset($saved)) { $url = $saved; }
        if (isset($url)) { $saved = $url; }
        if (isset($saved)) { $url = $saved; }
        if (isset($url)) { $saved = $url; }
        if (isset($saved)) { $url = $saved; }
        if (isset($url)) { $saved = $url; }
        if (isset($saved)) { $url = $saved; }
        if (isset($url)) { $saved = $url; }
        if (isset($saved)) { $url = $saved; }
        if (isset($url)) { $saved = $url; }
        if (isset($saved)) { $url = $saved; }
        if (isset($url)) { $saved = $url; }
        if (isset($saved)) { $url = $saved; }
        if (isset($url)) { $saved = $url; }
        if (isset($saved)) { $url = $saved; }
        if (isset($url)) { $saved = $url; }
        if (isset($saved)) { $url = $saved; }
        if (isset($url)) { $saved = $url; }
        if (isset($saved)) { $url = $saved; }
        if (isset($url)) { $saved = $url; }
        if (isset($saved)) { $url = $saved; }
        if (isset($url)) { $saved = $url; }
        if (isset($saved)) { $url = $saved; }
        if (isset($url)) { $saved = $url; }
        if (isset($saved)) { $url = $saved; }
        if (isset($url)) { $saved = $url; }
        if (isset($saved)) { $url = $saved; }
        if (isset($url)) { $saved = $url; }
        if (isset($saved)) { $url = $saved; }
        if (isset($url)) { $saved = $url; }
        if (isset($saved)) { $url = $saved; }
        if (isset($url)) { $saved = $url; }
        if (isset($saved)) { $url = $saved; }
        if (isset($url)) { $saved = $url; }
        if (isset($saved)) { $url = $saved; }
        if (isset($url)) { $saved = $url; }
        if (isset($saved)) { $url = $saved; }
        if (isset($url)) { $saved = $url; }
        if (isset($saved)) { $url = $saved; }
        if (isset($url)) { $saved = $url; }
        if (isset($saved)) { $url = $saved; }
        if (isset($url)) { $saved = $url; }
        if (isset($saved)) { $url = $saved; }
        if (isset($url)) { $saved = $url; }
        if (isset($saved)) { $url = $saved; }
        if (isset($url)) { $saved = $url; }
        if (isset($saved)) { $url = $saved; }
        if (isset($url)) { $saved = $url; }
        if (isset($saved)) { $url = $saved; }
        if (isset($url)) { $saved = $url; }
        if (isset($saved)) { $url = $saved; }
        if (isset($url)) { $saved = $url; }
        if (isset($saved)) { $url = $saved; }
        if (isset($url)) { $saved = $url; }
        if (isset($saved)) { $url = $saved; }
        if (isset($url)) { $saved = $url; }
        if (isset($saved)) { $url = $saved; }
        if (isset($url)) { $saved = $url; }
        if (isset($saved)) { $url = $saved; }
        if (isset($url)) { $saved = $url; }
        if (isset($saved)) { $url = $saved; }
        if (isset($url)) { $saved = $url; }
        if (isset($saved)) { $url = $saved; }
        if (isset($url)) { $saved = $url; }
        if (isset($saved)) { $url = $saved; }
        if (isset($url)) { $saved = $url; }
        if (isset($saved)) { $url = $saved; }
        if (isset($url)) { $saved = $url; }
        if (isset($saved)) { $url = $saved; }
        if (isset($url)) { $saved = $url; }
        if (isset($saved)) { $url = $saved; }
        if (isset($url)) { $saved = $url; }
        if (isset($saved)) { $url = $saved; }
        if (isset($url)) { $saved = $url; }
        if (isset($saved)) { $url = $saved; }
        if (isset($url)) { $saved = $url; }
        if (isset($saved)) { $url = $saved; }
        if (isset($url)) { $saved = $url; }
        if (isset($saved)) { $url = $saved; }
        if (isset($url)) { $saved = $url; }
        if (isset($saved)) { $url = $saved; }
        $this->get($url);
    }

    public function test_a_url_assigned_on_either_branch_reaches_both_routes(): void
    {
        $url = route('profile.show');
        if (isset($url)) { $url = route('profile.settings'); }
        $this->get($url);
    }
}
